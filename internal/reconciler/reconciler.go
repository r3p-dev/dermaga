// Package reconciler implements DEP-10 startup reconciliation for dermaga:
// ensuring exactly one live release and one route per active app, repairing
// missing infrastructure or unit files, starting stopped live units, cleaning
// orphaned files and leftover verify routers, and reporting foreign files without touching them.
package reconciler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/deploy"
	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

// Config configures file directories and safety parameters for reconciliation.
type Config struct {
	QuadletDir        string
	TraefikDynamicDir string
	EnvDir            string // release env files; a re-rendered unit references one only if it exists
	AllowEmptyDBPrune bool
	MasterKey         []byte // opens database credentials to restore a missing password secret (DB-4)
	// UserUnitDir (~/.config/systemd/user) and TraefikDir (~/.local/share/dermaga/traefik) hold
	// the Traefik sockets and static config. When either is empty the Traefik step is skipped.
	UserUnitDir string
	TraefikDir  string
	// HookRelayRootfsDir, BinaryPath, and SocketDir configure the rootless hook-relay container (DEC-30).
	HookRelayRootfsDir string
	BinaryPath         string
	SocketDir          string
	// DrainGrace is how long a release that lost its traffic before the restart keeps running
	// before it is stopped (default deploy.DefaultDrainGrace).
	DrainGrace time.Duration
	// ACMECAServer is the test-only certificate authority (traefik.ACMECAEnv, DEC-44); only an https://
	// directory is used, and traefik.yml keeps dermaga's marker.
	ACMECAServer string
	// PullBackoffs overrides the retry delays between Traefik image pull attempts (default 5s, 15s, 45s, 5m).
	PullBackoffs []time.Duration
	// Now and After allow tests to inject a fake clock for pull retry loops.
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time
}

// Report records the outcome of a reconciliation pass (DEP-10).
type Report struct {
	OrphansRemoved       []string `json:"orphans_removed"`
	FilesReRendered      []string `json:"files_re_rendered"`
	UnitsStarted         []string `json:"units_started"`
	VerifyRoutersCleaned []string `json:"verify_routers_cleaned"`
	SwitchesRecovered    []string `json:"switches_recovered"`
	Draining             []string `json:"draining"` // "<app> r<n>": stopped after DrainGrace
	// TraefikForeign: Traefik's unit, sockets or static config have no dermaga marker (e.g. vps-setup.sh
	// runs its own Traefik); the daemon then fetches dermaga's image ahead (PullTraefikImage).
	TraefikForeign       bool     `json:"traefik_foreign"`
	ForeignFilesReported []string `json:"foreign_files_reported"`
	// RoutesRefused: app routes that claim the panel domain, taken out of Traefik (APP-2, PNL-1).
	RoutesRefused []string `json:"routes_refused,omitempty"`
	// TraefikRestartPending: Traefik's unit changed to an image not on the server yet; the old Traefik
	// keeps serving and the daemon restarts it once the image is there (PullAndRestartTraefik).
	TraefikRestartPending bool `json:"traefik_restart_pending,omitempty"`
	SafeDefaultTriggered  bool `json:"safe_default_triggered,omitempty"`
	// DatabaseErrors: "<database>: <reason>" for each database that could not be restored or started.
	DatabaseErrors []string `json:"database_errors,omitempty"`
	// LiveImagesMissing: live releases not started because their pinned image is missing; the daemon
	// pulls it under the pull limit, then starts the unit (deploy.Engine.PullAndStart).
	LiveImagesMissing []MissingImage `json:"live_images_missing,omitempty"`
}

// MissingImage is a live release whose image has to be pulled before its unit starts.
type MissingImage struct {
	AppID        string `json:"app_id"`
	DeploymentID string `json:"deployment_id"`
	Service      string `json:"service"`
	ImageRef     string `json:"image_ref"`
}

// Reconciler inspects the persistent store and host filesystem to achieve self-healing.
type Reconciler struct {
	host   host.Host
	store  *store.Store
	cfg    Config
	drains sync.WaitGroup

	pullMu      sync.Mutex
	pullRunning bool
	pullRestart bool
	pullWake    chan struct{}
	pullLastErr string
	pullNextAt  time.Time
}

// New initializes a new Reconciler.
func New(h host.Host, s *store.Store, cfg Config) *Reconciler {
	if cfg.DrainGrace <= 0 {
		cfg.DrainGrace = deploy.DefaultDrainGrace
	}
	return &Reconciler{
		host:  h,
		store: s,
		cfg:   cfg,
	}
}

// Reconcile executes a full reconciliation cycle per DEP-10.
func (r *Reconciler) Reconcile(ctx context.Context) (*Report, error) {
	report := &Report{
		OrphansRemoved:       []string{},
		FilesReRendered:      []string{},
		UnitsStarted:         []string{},
		VerifyRoutersCleaned: []string{},
		SwitchesRecovered:    []string{},
		Draining:             []string{},
		ForeignFilesReported: []string{},
	}

	// Ensure directories exist
	if err := r.host.MkdirAll(r.cfg.QuadletDir, 0755); err != nil {
		return nil, fmt.Errorf("ensuring quadlet dir %q: %w", r.cfg.QuadletDir, err)
	}
	if err := r.host.MkdirAll(r.cfg.TraefikDynamicDir, 0755); err != nil {
		return nil, fmt.Errorf("ensuring traefik dynamic dir %q: %w", r.cfg.TraefikDynamicDir, err)
	}

	// 0. A switch interrupted by a crash or reboot: the route file decides (DEP-10).
	if err := r.recoverSwitches(ctx, report); err != nil {
		return nil, err
	}

	// 1. Fetch active apps and their active deployments from SQLite
	activeApps, err := r.store.GetActiveApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetching active apps from store: %w", err)
	}

	// Maps for fast lookup
	// activeUnits: app-<unit name>-r<num>.container -> ActiveAppRecord. A stopped app has none, so its
	// unit goes as an orphan and nothing starts it (RUN-4); its route stays.
	activeUnits := make(map[string]store.ActiveAppRecord)
	// activeAppNames: <unit name> -> ActiveAppRecord
	activeAppNames := make(map[name.Unit]store.ActiveAppRecord)
	for _, rec := range activeApps {
		if !rec.App.Stopped() {
			activeUnits[name.AppQuadletFilename(rec.App.UnitName, rec.Deployment.ReleaseNumber)] = rec
		}
		activeAppNames[rec.App.UnitName] = rec
	}

	daemonReloadNeeded := false

	databases, err := r.store.ListDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetching databases from store: %w", err)
	}
	volumes, err := r.store.ListVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetching volumes from store: %w", err)
	}

	// 2. Reconcile Quadlet Directory
	quadletEntries, err := r.host.ReadDir(r.cfg.QuadletDir)
	if err != nil {
		return nil, fmt.Errorf("reading quadlet dir: %w", err)
	}

	networks := make(map[string]string) // project network -> project ID
	for _, a := range activeApps {
		networks[name.ProjectNetworkName(a.App.ProjectID)] = a.App.ProjectID
	}
	for _, d := range databases {
		networks[name.ProjectNetworkName(d.ProjectID)] = d.ProjectID
	}
	projects, err := r.store.ListProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetching projects from store: %w", err)
	}

	foundUnitsOnDisk := make(map[string]bool)
	draining := make(map[string]bool)
	hasNetworkUnit := false

	for _, entry := range quadletEntries {
		if entry.IsDir() {
			continue
		}
		fname := entry.Name()
		filePath := filepath.Join(r.cfg.QuadletDir, fname)

		if fname == fmt.Sprintf("%s.network", name.BridgeNetworkName()) {
			content, err := r.host.ReadFile(filePath)
			if err == nil && quadlet.HasNetworkMarker(string(content), name.BridgeNetworkName()) {
				hasNetworkUnit = true
				continue
			}
			// web.network exists without dermaga marker: foreign, never rewritten (DEC-17)
			report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
			hasNetworkUnit = true
			continue
		}

		if network, ok := strings.CutSuffix(fname, ".network"); ok && strings.HasPrefix(network, name.ProjectNetworkPrefix) {
			content, err := r.host.ReadFile(filePath)
			if err != nil || !quadlet.HasNetworkMarker(string(content), network) {
				report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
			} else if !slices.ContainsFunc(projects, func(p store.Project) bool { return name.ProjectNetworkName(p.ID) == network }) {
				if err := deploy.RemoveNetwork(ctx, r.host, r.cfg.QuadletDir, network); err == nil {
					report.OrphansRemoved = append(report.OrphansRemoved, fname)
				}
			}
			continue
		}

		if fname == quadlet.TraefikContainerFile && r.traefikEnabled() {
			continue // handled by ensureTraefik
		}
		if fname == quadlet.HookRelayContainerFile && r.hookRelayEnabled() {
			continue // handled by ensureHookRelay
		}

		if strings.HasPrefix(fname, name.AppPrefix) && strings.HasSuffix(fname, ".container") {
			appName, relNum, ok := parseContainerFilename(fname)
			if !ok {
				report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
				continue
			}
			content, err := r.host.ReadFile(filePath)
			if err != nil || !quadlet.HasContainerMarker(string(content), appName) {
				// Foreign file: matches name pattern but lacks explicit ownership marker!
				// DEP-10: reported, never touched.
				report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
				continue
			}

			// This is an authentic dermaga-managed container unit
			if _, isActive := activeUnits[fname]; isActive {
				foundUnitsOnDisk[fname] = true
			} else {
				// Candidate orphan unit!
				// Safe default: if DB has 0 active apps, do NOT prune managed units!
				if len(activeApps) == 0 && !r.cfg.AllowEmptyDBPrune {
					report.SafeDefaultTriggered = true
					continue
				}
				if r.wasLive(ctx, appName, relNum) {
					// It served traffic until the switch (or was draining): same grace as a normal
					// switch before it stops; its unit and env file stay until then.
					draining[fname] = true
					report.Draining = append(report.Draining, fmt.Sprintf("%s r%d", appName, relNum))
					r.drainAndStop(appName, relNum)
					continue
				}
				if err := deploy.RemoveReleaseUnit(ctx, r.host, r.cfg.QuadletDir, r.cfg.EnvDir, appName, relNum); err == nil {
					report.OrphansRemoved = append(report.OrphansRemoved, fname)
					daemonReloadNeeded = true
				}
			}
		} else if !r.ownsDatabaseOrVolumeFile(fname, databases, volumes) {
			// Foreign file, or a database unit without a row! Never touch, report per DEP-10
			report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
		}
	}

	// 2a'. Env files (runtime secrets) of releases with neither a live nor a draining unit, e.g.
	// after a crash between removing a unit and its env file.
	if r.cfg.EnvDir != "" && (len(activeApps) > 0 || r.cfg.AllowEmptyDBPrune) {
		envEntries, _ := r.host.ReadDir(r.cfg.EnvDir)
		for _, entry := range envEntries {
			fname := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(fname, ".env") {
				continue
			}
			unit := name.AppPrefix + strings.TrimSuffix(fname, ".env") + ".container"
			if _, live := activeUnits[unit]; live || draining[unit] {
				continue
			}
			if err := r.host.Remove(filepath.Join(r.cfg.EnvDir, fname)); err == nil {
				report.OrphansRemoved = append(report.OrphansRemoved, fname)
			}
		}
	}

	// 2a. Re-render missing web.network if absent
	if !hasNetworkUnit {
		netSpec := quadlet.NetworkSpec{
			NetworkName: name.BridgeNetworkName(),
		}
		netData, err := quadlet.RenderNetwork(netSpec)
		if err != nil {
			return nil, fmt.Errorf("rendering network unit: %w", err)
		}
		netPath := filepath.Join(r.cfg.QuadletDir, fmt.Sprintf("%s.network", name.BridgeNetworkName()))
		if err := r.host.WriteFileAtomic(netPath, netData, 0644); err != nil {
			return nil, fmt.Errorf("writing network unit: %w", err)
		}
		report.FilesReRendered = append(report.FilesReRendered, fmt.Sprintf("%s.network", name.BridgeNetworkName()))
		daemonReloadNeeded = true
	}

	// 2a-net. The network of every project with an app online or a database (NET-1). A unit of one of
	// its parts cannot start without the file.
	for _, projectID := range networks {
		netFile, netData, err := deploy.ProjectNetworkUnit(projectID)
		if err != nil {
			return nil, fmt.Errorf("rendering a project's network: %w", err)
		}
		if slices.Contains(report.ForeignFilesReported, netFile) {
			continue
		}
		netPath := filepath.Join(r.cfg.QuadletDir, netFile)
		if old, err := r.host.ReadFile(netPath); err == nil && string(old) == string(netData) {
			continue
		}
		if err := r.host.WriteFileAtomic(netPath, netData, 0644); err != nil {
			return nil, fmt.Errorf("writing a project's network: %w", err)
		}
		report.FilesReRendered = append(report.FilesReRendered, netFile)
		daemonReloadNeeded = true
	}

	// 2a-vol. Ensure .volume Quadlet units exist for all managed volumes (VOL-1).
	for _, v := range volumes {
		volFile := name.VolumeQuadletFilename(v.Name)
		volPath := filepath.Join(r.cfg.QuadletDir, volFile)
		volData, err := quadlet.RenderVolume(quadlet.VolumeSpec{VolumeName: v.Name})
		if err != nil {
			continue
		}
		if existing, err := r.host.ReadFile(volPath); err != nil {
			if err := r.host.WriteFileAtomic(volPath, volData, 0644); err == nil {
				report.FilesReRendered = append(report.FilesReRendered, volFile)
				daemonReloadNeeded = true
			}
		} else if quadlet.HasVolumeMarker(string(existing), v.Name) && string(existing) != string(volData) {
			if err := r.host.WriteFileAtomic(volPath, volData, 0644); err == nil {
				report.FilesReRendered = append(report.FilesReRendered, volFile)
				daemonReloadNeeded = true
			}
		}
	}

	// 2a-db. Units, env files and password secrets of databases (DB-9)
	databasesChanged, databaseStarts := r.reconcileDatabases(ctx, databases, report)
	daemonReloadNeeded = daemonReloadNeeded || databasesChanged

	// 2b. Re-render missing Quadlet units for active apps
	for unitFilename, rec := range activeUnits {
		if !foundUnitsOnDisk[unitFilename] {
			cSpec, err := r.unitSpecFor(rec)
			if err != nil {
				return nil, fmt.Errorf("container unit for %s: %w", rec.App.Name, err)
			}
			cData, err := quadlet.RenderContainer(cSpec)
			if err != nil {
				return nil, fmt.Errorf("rendering container unit for %s: %w", rec.App.Name, err)
			}
			cPath := filepath.Join(r.cfg.QuadletDir, unitFilename)
			if err := r.host.WriteFileAtomic(cPath, cData, 0644); err != nil {
				return nil, fmt.Errorf("writing container unit for %s: %w", rec.App.Name, err)
			}
			report.FilesReRendered = append(report.FilesReRendered, unitFilename)
			daemonReloadNeeded = true
		}
	}

	// 2b'. Traefik units and static config (HOST-6)
	traefikOwned, traefikChanged := false, false
	if r.traefikEnabled() {
		traefikOwned, traefikChanged, err = r.ensureTraefik(report)
		if err != nil {
			return nil, err
		}
		report.TraefikForeign = !traefikOwned
		if traefikChanged {
			daemonReloadNeeded = true
		}
	}

	// 2b2. Ensure hook-relay unit for the panel domain, or a GitHub App with a hook_domain (DEC-30, DEC-52)
	relayOwned, relayDesired, relayChanged, err := r.ensureHookRelay(ctx, report)
	if err != nil {
		return nil, err
	}
	if relayChanged {
		daemonReloadNeeded = true
	}

	// 2c. Reload systemd daemon if Quadlet units changed
	if daemonReloadNeeded {
		if _, err := r.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
			return nil, fmt.Errorf("reloading systemd user daemon: %w", err)
		}
	}

	if relayOwned && relayDesired {
		action := "start"
		if relayChanged {
			action = "restart"
		}
		if _, err := r.host.RunCommand(ctx, "systemctl", "--user", action, "--no-block", quadlet.HookRelayServiceName); err != nil {
			return nil, fmt.Errorf("starting hook-relay: %w", err)
		}
	}

	// 2d. Start Traefik without blocking: the first start pulls the image and the daemon must
	// not wait on systemctl start (CONVENTIONS §4).
	if traefikOwned {
		if _, err := r.host.RunCommand(ctx, "systemctl", "--user", "enable", "--now",
			quadlet.TraefikHTTPSocketFile, quadlet.TraefikHTTPSSocketFile); err != nil {
			return nil, fmt.Errorf("enabling traefik sockets: %w", err)
		}
		action := "start"
		// a pull that failed or was cut off left the unit current but the old image running
		running, inspectErr := r.host.RunCommand(ctx, "podman", "inspect", quadlet.TraefikContainerName, "--format", "{{.ImageName}}")
		if traefikChanged || (inspectErr == nil && !traefik.RunsPinnedImage(strings.TrimSpace(string(running)))) {
			action = "restart"
			if _, err := r.host.RunCommand(ctx, "podman", "image", "exists", traefik.Image); err != nil {
				action, report.TraefikRestartPending = "", true // the daemon pulls first (StartTraefikPull)
			}
		} else if inspectErr != nil {
			if _, err := r.host.RunCommand(ctx, "podman", "image", "exists", traefik.Image); err != nil {
				action, report.TraefikRestartPending = "", true
			}
		}
		if action != "" {
			if _, err := r.host.RunCommand(ctx, "systemctl", "--user", action, "--no-block", quadlet.TraefikServiceName); err != nil {
				return nil, fmt.Errorf("starting traefik: %w", err)
			}
		}
	}

	// 2e. Databases before the apps that use them, without blocking: the image may have to be pulled
	for _, d := range databaseStarts {
		if _, err := r.host.RunCommand(ctx, "systemctl", "--user", d.action, "--no-block", d.service); err != nil {
			report.DatabaseErrors = append(report.DatabaseErrors, fmt.Sprintf("%s: %v", d.service, err))
			continue
		}
		report.UnitsStarted = append(report.UnitsStarted, d.service)
	}

	// 3. Start stopped live units
	for _, rec := range activeUnits {
		serviceName := name.AppServiceName(rec.App.UnitName, rec.Deployment.ReleaseNumber)
		out, err := r.host.RunCommand(ctx, "systemctl", "--user", "is-active", serviceName)
		status := strings.TrimSpace(string(out))
		if err != nil || status != "active" {
			// Starting a unit whose pinned image is missing would wait for the unit's own pull, without
			// limit, retries or digest check: the daemon pulls it instead and starts the unit after that.
			if ref := rec.Deployment.ImageRef; strings.Contains(ref, "@sha256:") {
				if _, err := r.host.RunCommand(ctx, "podman", "image", "exists", ref); err != nil {
					report.LiveImagesMissing = append(report.LiveImagesMissing, MissingImage{AppID: rec.App.ID, DeploymentID: rec.Deployment.ID, Service: serviceName, ImageRef: ref})
					continue
				}
			}
			if _, startErr := r.host.RunCommand(ctx, "systemctl", "--user", "start", serviceName); startErr != nil {
				return nil, fmt.Errorf("starting live unit %s: %w", serviceName, startErr)
			}
			report.UnitsStarted = append(report.UnitsStarted, serviceName)
		}
	}

	// 4. Reconcile Traefik Dynamic Directory
	traefikEntries, err := r.host.ReadDir(r.cfg.TraefikDynamicDir)
	if err != nil {
		return nil, fmt.Errorf("reading traefik dynamic dir: %w", err)
	}

	foundConfigsOnDisk := make(map[string]bool)
	panelDomain, _ := r.store.GetSetting(ctx, access.SettingPanelDomain)
	panelDomain = strings.ToLower(panelDomain)
	hasGlobalConfig := false
	hasHookDomainConfig := false

	for _, entry := range traefikEntries {
		if entry.IsDir() {
			continue
		}
		fname := entry.Name()
		filePath := filepath.Join(r.cfg.TraefikDynamicDir, fname)

		if fname == "00-global.yml" {
			content, err := r.host.ReadFile(filePath)
			if err == nil && traefik.HasGlobalMarker(string(content)) {
				hasGlobalConfig = true
				continue
			}
			// Foreign global config!
			report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
			continue
		}

		if fname == traefik.PanelFileName {
			content, err := r.host.ReadFile(filePath)
			if err != nil || !traefik.HasPanelMarker(string(content)) {
				report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
			}
			continue
		}

		if fname == traefik.HookDomainFileName {
			content, err := r.host.ReadFile(filePath)
			if err == nil && traefik.HasHookDomainMarker(string(content)) {
				hasHookDomainConfig = true
				continue
			}
			report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
			continue
		}

		// Leftover verify router check: app-*-verify.yml
		if strings.HasPrefix(fname, name.AppPrefix) && strings.HasSuffix(fname, "-verify.yml") {
			appName := name.Unit(strings.TrimSuffix(strings.TrimPrefix(fname, name.AppPrefix), "-verify.yml"))
			content, err := r.host.ReadFile(filePath)
			if err != nil || !traefik.HasAppMarker(string(content), appName) {
				// Foreign file matching name pattern without ownership marker!
				report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
				continue
			}
			if err := r.host.Remove(filePath); err == nil {
				report.VerifyRoutersCleaned = append(report.VerifyRoutersCleaned, fname)
			}
			continue
		}

		// App routing config check: app-<name>.yml
		if strings.HasPrefix(fname, name.AppPrefix) && strings.HasSuffix(fname, ".yml") {
			appName := name.Unit(strings.TrimSuffix(strings.TrimPrefix(fname, name.AppPrefix), ".yml"))
			content, err := r.host.ReadFile(filePath)
			if err != nil || !traefik.HasAppMarker(string(content), appName) {
				// Foreign file matching name pattern without ownership marker!
				report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
				continue
			}
			if panelDomain != "" && strings.Contains(strings.ToLower(string(content)), "host(`"+panelDomain+"`)") {
				// claims the panel domain (saved before it became the panel's): out of Traefik (PNL-1)
				if err := r.host.Remove(filePath); err == nil {
					report.RoutesRefused = append(report.RoutesRefused, fname)
				}
				continue
			}
			if _, isActive := activeAppNames[appName]; isActive {
				foundConfigsOnDisk[fname] = true
			} else {
				// Candidate orphan config!
				// Safe default: if DB has 0 active apps, do NOT prune managed configs!
				if len(activeApps) == 0 && !r.cfg.AllowEmptyDBPrune {
					report.SafeDefaultTriggered = true
					continue
				}
				if err := r.host.Remove(filePath); err == nil {
					report.OrphansRemoved = append(report.OrphansRemoved, fname)
				}
			}
			continue
		}

		// Foreign file! Never touch, report per DEP-10
		report.ForeignFilesReported = append(report.ForeignFilesReported, fname)
	}

	// 4a. Re-render missing 00-global.yml if absent
	if !hasGlobalConfig {
		globalData, err := traefik.RenderGlobal(traefik.GlobalSpec{})
		if err != nil {
			return nil, fmt.Errorf("rendering global dynamic config: %w", err)
		}
		globalPath := filepath.Join(r.cfg.TraefikDynamicDir, "00-global.yml")
		if err := r.host.WriteFileAtomic(globalPath, globalData, 0644); err != nil {
			return nil, fmt.Errorf("writing global dynamic config: %w", err)
		}
		report.FilesReRendered = append(report.FilesReRendered, "00-global.yml")
	}

	// 4a2. Re-render missing 01-hook-domain.yml when hook_domain is configured (TLS-5, APP-2)
	if !hasHookDomainConfig {
		if hookDomain, err := r.store.GetSetting(ctx, "hook_domain"); err == nil && hookDomain != "" {
			if err := r.EnsureHookDomain(ctx, hookDomain); err != nil {
				return nil, err
			}
			report.FilesReRendered = append(report.FilesReRendered, traefik.HookDomainFileName)
		}
	}

	// 4b. Re-render missing Traefik dynamic configs for active apps
	for appName, rec := range activeAppNames {
		configFilename := name.AppDynamicFilename(appName)
		if rec.App.InternalOnly { // NET-2: a route left by a switch that did not finish is removed
			if foundConfigsOnDisk[configFilename] {
				if err := r.writeAppRoute(ctx, rec); err != nil {
					return nil, err
				}
				report.OrphansRemoved = append(report.OrphansRemoved, configFilename)
			}
			continue
		}
		if !foundConfigsOnDisk[configFilename] {
			if err := r.writeAppRoute(ctx, rec); errors.Is(err, traefik.ErrPanelDomain) {
				if !slices.Contains(report.RoutesRefused, configFilename) {
					report.RoutesRefused = append(report.RoutesRefused, configFilename)
				}
				continue
			} else if err != nil {
				return nil, err
			}
			report.FilesReRendered = append(report.FilesReRendered, configFilename)
		}
	}

	return report, nil
}

// EnsureHookDomain renders and atomically writes 01-hook-domain.yml for the given domain (TLS-5, APP-2).
func (r *Reconciler) EnsureHookDomain(ctx context.Context, domain string) error {
	if r.cfg.TraefikDynamicDir == "" {
		return nil
	}
	hookPath := filepath.Join(r.cfg.TraefikDynamicDir, traefik.HookDomainFileName)
	if existing, err := r.host.ReadFile(hookPath); err == nil && !traefik.HasHookDomainMarker(string(existing)) {
		return fmt.Errorf("refusing to overwrite foreign %s without dermaga marker", traefik.HookDomainFileName)
	}
	backendURL := ""
	if r.githubConnected(ctx) && r.hookRelayEnabled() {
		backendURL = quadlet.HookRelayBackendURL
	}
	data, err := traefik.RenderHookDomain(domain, backendURL)
	if err != nil {
		return fmt.Errorf("rendering hook domain config: %w", err)
	}
	if err := r.host.WriteFileAtomic(hookPath, data, 0644); err != nil {
		return fmt.Errorf("writing hook domain config: %w", err)
	}
	return nil
}

// EnsureGitHubRelay installs/starts hook-relay and updates 01-hook-domain.yml to route to it (GHA-1, DEC-30).
func (r *Reconciler) EnsureGitHubRelay(ctx context.Context, hookDomain string) error {
	if r.hookRelayEnabled() {
		report := &Report{}
		owned, desired, changed, err := r.ensureHookRelay(ctx, report)
		if err != nil {
			return err
		}
		if changed {
			if _, err := r.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
				return fmt.Errorf("reloading systemd user daemon: %w", err)
			}
		}
		if owned && desired {
			action := "start"
			if changed {
				action = "restart"
			}
			if _, err := r.host.RunCommand(ctx, "systemctl", "--user", action, "--no-block", quadlet.HookRelayServiceName); err != nil {
				return fmt.Errorf("starting hook-relay: %w", err)
			}
		}
	}
	if hookDomain != "" {
		return r.EnsureHookDomain(ctx, hookDomain)
	}
	return nil
}

// RemoveGitHubRelay removes 01-hook-domain.yml on Disconnect (GHA-6), and stops and removes
// hook-relay.container unless the panel needs it.
func (r *Reconciler) RemoveGitHubRelay(ctx context.Context) error {
	// the relay also carries the public panel (PNL-1): it stays while there is a panel domain
	if panelDomain, _ := r.store.GetSetting(ctx, access.SettingPanelDomain); r.hookRelayEnabled() && panelDomain == "" {
		relayPath := filepath.Join(r.cfg.QuadletDir, quadlet.HookRelayContainerFile)
		if existing, err := r.host.ReadFile(relayPath); err == nil {
			if !quadlet.HasUnitMarker(string(existing), quadlet.HookRelayContainerFile) {
				return fmt.Errorf("refusing to remove foreign %s without dermaga marker", quadlet.HookRelayContainerFile)
			}
			_, _ = r.host.RunCommand(ctx, "systemctl", "--user", "stop", quadlet.HookRelayServiceName)
			if err := r.host.Remove(relayPath); err != nil {
				return fmt.Errorf("removing %s: %w", quadlet.HookRelayContainerFile, err)
			}
			_, _ = r.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
		}
	}
	return r.RemoveHookDomain()
}

// RemoveHookDomain removes 01-hook-domain.yml: on Disconnect, and once GitHub accepted the webhook
// on the panel domain (GHA-9).
func (r *Reconciler) RemoveHookDomain() error {
	if r.cfg.TraefikDynamicDir == "" {
		return nil
	}
	hookPath := filepath.Join(r.cfg.TraefikDynamicDir, traefik.HookDomainFileName)
	existing, err := r.host.ReadFile(hookPath)
	if err != nil {
		return nil
	}
	if !traefik.HasHookDomainMarker(string(existing)) {
		return fmt.Errorf("refusing to remove foreign %s without dermaga marker", traefik.HookDomainFileName)
	}
	if err := r.host.Remove(hookPath); err != nil {
		return fmt.Errorf("removing %s: %w", traefik.HookDomainFileName, err)
	}
	return nil
}

func (r *Reconciler) hookRelayEnabled() bool {
	return r.cfg.QuadletDir != "" && r.cfg.HookRelayRootfsDir != "" && r.cfg.BinaryPath != "" && r.cfg.SocketDir != ""
}

func (r *Reconciler) githubConnected(ctx context.Context) bool {
	if r.store == nil {
		return false
	}
	appID, err := r.store.GetSetting(ctx, "github_app_id")
	return err == nil && appID != ""
}

func (r *Reconciler) ensureHookRelay(ctx context.Context, report *Report) (owned, desired, changed bool, err error) {
	if !r.hookRelayEnabled() {
		return false, false, false, nil
	}
	hookDomain, _ := r.store.GetSetting(ctx, "hook_domain")
	panelDomain, _ := r.store.GetSetting(ctx, access.SettingPanelDomain)
	// The relay carries the public panel (PNL-1) and, until it moves there (GHA-9), the hook domain's webhooks.
	desired = panelDomain != "" || (r.githubConnected(ctx) && strings.TrimSpace(hookDomain) != "")
	relayPath := filepath.Join(r.cfg.QuadletDir, quadlet.HookRelayContainerFile)

	if !desired {
		if existing, err := r.host.ReadFile(relayPath); err == nil {
			if !quadlet.HasUnitMarker(string(existing), quadlet.HookRelayContainerFile) {
				report.ForeignFilesReported = append(report.ForeignFilesReported, quadlet.HookRelayContainerFile)
				return false, false, false, nil
			}
			_, _ = r.host.RunCommand(ctx, "systemctl", "--user", "stop", quadlet.HookRelayServiceName)
			if err := r.host.Remove(relayPath); err != nil {
				return false, false, false, fmt.Errorf("removing orphaned %s: %w", quadlet.HookRelayContainerFile, err)
			}
			report.OrphansRemoved = append(report.OrphansRemoved, quadlet.HookRelayContainerFile)
			return false, false, true, nil
		}
		return false, false, false, nil
	}

	if err := r.host.MkdirAll(r.cfg.HookRelayRootfsDir, 0755); err != nil {
		return false, true, false, fmt.Errorf("creating hook-relay rootfs dir: %w", err)
	}
	unitBytes, err := quadlet.RenderHookRelay(quadlet.HookRelaySpec{
		RootfsDir:  r.cfg.HookRelayRootfsDir,
		BinaryPath: r.cfg.BinaryPath,
		SocketDir:  r.cfg.SocketDir,
	})
	if err != nil {
		return false, true, false, fmt.Errorf("rendering %s: %w", quadlet.HookRelayContainerFile, err)
	}

	existing, err := r.host.ReadFile(relayPath)
	if err == nil {
		if !quadlet.HasUnitMarker(string(existing), quadlet.HookRelayContainerFile) {
			report.ForeignFilesReported = append(report.ForeignFilesReported, quadlet.HookRelayContainerFile)
			return false, true, false, nil
		}
		if string(existing) == string(unitBytes) {
			return true, true, false, nil
		}
	}
	if err := r.host.WriteFileAtomic(relayPath, unitBytes, 0644); err != nil {
		return false, true, false, fmt.Errorf("writing %s: %w", quadlet.HookRelayContainerFile, err)
	}
	report.FilesReRendered = append(report.FilesReRendered, quadlet.HookRelayContainerFile)
	return true, true, true, nil
}

func (r *Reconciler) traefikEnabled() bool {
	return r.cfg.UserUnitDir != "" && r.cfg.TraefikDir != ""
}

// ensureTraefik writes the Traefik container unit, its two sockets and its static config when
// they are missing, or when dermaga owns them and their content is out of date (a new dermaga
// release can pin a new image). A file without dermaga's marker is foreign: reported, never
// touched, and Traefik is then not started by dermaga (e.g. vps-setup.sh's own Traefik).
func (r *Reconciler) ensureTraefik(report *Report) (owned, changed bool, err error) {
	container, err := quadlet.RenderTraefik(quadlet.TraefikSpec{
		Image:      traefik.Image,
		ConfigDir:  r.cfg.TraefikDir,
		DynamicDir: r.cfg.TraefikDynamicDir,
	})
	if err != nil {
		return false, false, fmt.Errorf("rendering traefik unit: %w", err)
	}
	httpSocket, err := quadlet.RenderSocket(quadlet.TraefikHTTPSocketFile, quadlet.TraefikHTTPSocket())
	if err != nil {
		return false, false, fmt.Errorf("rendering traefik http socket: %w", err)
	}
	httpsSocket, err := quadlet.RenderSocket(quadlet.TraefikHTTPSSocketFile, quadlet.TraefikHTTPSSocket())
	if err != nil {
		return false, false, fmt.Errorf("rendering traefik https socket: %w", err)
	}
	staticSpec := traefik.StaticSpec{ACMEStorage: "/etc/traefik/acme.json"}
	if r.store != nil {
		staticSpec.ACMEEmail, _ = r.store.GetSetting(context.Background(), access.SettingACMEEmail) // INST-13, optional
	}
	if strings.HasPrefix(r.cfg.ACMECAServer, "https://") {
		staticSpec.CAServer, staticSpec.CACertificates = r.cfg.ACMECAServer, []string{traefik.ACMECAFile}
	}
	static, err := traefik.RenderStatic(staticSpec)
	if err != nil {
		return false, false, fmt.Errorf("rendering traefik static config: %w", err)
	}

	files := []struct {
		path  string
		data  []byte
		owned func(string) bool
	}{
		{filepath.Join(r.cfg.QuadletDir, quadlet.TraefikContainerFile), container,
			func(c string) bool { return quadlet.HasUnitMarker(c, quadlet.TraefikContainerFile) }},
		{filepath.Join(r.cfg.UserUnitDir, quadlet.TraefikHTTPSocketFile), httpSocket,
			func(c string) bool { return quadlet.HasUnitMarker(c, quadlet.TraefikHTTPSocketFile) }},
		{filepath.Join(r.cfg.UserUnitDir, quadlet.TraefikHTTPSSocketFile), httpsSocket,
			func(c string) bool { return quadlet.HasUnitMarker(c, quadlet.TraefikHTTPSSocketFile) }},
		{filepath.Join(r.cfg.TraefikDir, "traefik.yml"), static,
			func(c string) bool { first, _, _ := strings.Cut(c, "\n"); return first == traefik.StaticMarker() }},
	}

	owned = true
	for _, f := range files {
		current, readErr := r.host.ReadFile(f.path)
		switch {
		case readErr == nil && string(current) == string(f.data):
			continue
		case readErr == nil && !f.owned(string(current)):
			report.ForeignFilesReported = append(report.ForeignFilesReported, filepath.Base(f.path))
			owned = false
			continue
		}
		if err := r.host.WriteFileAtomic(f.path, f.data, 0644); err != nil {
			return false, false, fmt.Errorf("writing %s: %w", f.path, err)
		}
		report.FilesReRendered = append(report.FilesReRendered, filepath.Base(f.path))
		changed = true
	}
	return owned, changed, nil
}

// DefaultPullBackoffs defines the capped retry schedule for Traefik image pulls:
// 5 s, 15 s, 45 s, then every 5 min until success or context cancellation.
var DefaultPullBackoffs = []time.Duration{
	5 * time.Second,
	15 * time.Second,
	45 * time.Second,
	5 * time.Minute,
}

// PullTraefikImage performs a single check-and-pull of dermaga's pinned Traefik image.
func (r *Reconciler) PullTraefikImage(ctx context.Context) error {
	if _, err := r.host.RunCommand(ctx, "podman", "image", "exists", traefik.Image); err == nil {
		return nil
	}
	if out, err := r.host.RunCommand(ctx, "podman", "pull", "--quiet", traefik.Image); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("pulling %s: %w: %s", traefik.Image, err, msg)
		}
		return fmt.Errorf("pulling %s: %w", traefik.Image, err)
	}
	return nil
}

// StartTraefikPull ensures at most one background retry loop is pulling dermaga's pinned
// Traefik image. If a loop is already running, it wakes it immediately and upgrades restart
// if requested.
func (r *Reconciler) StartTraefikPull(ctx context.Context, restart bool) {
	r.pullMu.Lock()
	if restart {
		r.pullRestart = true
	}
	if r.pullWake == nil {
		r.pullWake = make(chan struct{}, 1)
	}
	if r.pullRunning {
		r.pullMu.Unlock()
		return
	}
	r.pullRunning = true
	r.pullMu.Unlock()

	go r.runTraefikPullLoop(ctx)
}

// WakeTraefikPull triggers an immediate retry if a Traefik pull loop is waiting on backoff.
func (r *Reconciler) WakeTraefikPull() {
	r.pullMu.Lock()
	ch := r.pullWake
	r.pullMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// PullStatus returns the last recorded Traefik pull error and next scheduled retry time.
func (r *Reconciler) PullStatus() (string, time.Time) {
	r.pullMu.Lock()
	defer r.pullMu.Unlock()
	return r.pullLastErr, r.pullNextAt
}

// IsPullRunning reports whether the single-flight Traefik pull loop is active.
func (r *Reconciler) IsPullRunning() bool {
	r.pullMu.Lock()
	defer r.pullMu.Unlock()
	return r.pullRunning
}

func (r *Reconciler) runTraefikPullLoop(ctx context.Context) {
	defer func() {
		r.pullMu.Lock()
		r.pullRunning = false
		r.pullMu.Unlock()
	}()

	nowFn := r.cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	afterFn := r.cfg.After
	if afterFn == nil {
		afterFn = time.After
	}
	backoffs := r.cfg.PullBackoffs
	if len(backoffs) == 0 {
		backoffs = DefaultPullBackoffs
	}

	failures := 0
	for {
		if ctx.Err() != nil {
			return
		}
		err := r.PullTraefikImage(ctx)
		if err == nil {
			r.clearPullState(ctx)
			r.pullMu.Lock()
			doRestart := r.pullRestart
			r.pullRestart = false
			r.pullMu.Unlock()
			if doRestart {
				if _, rErr := r.host.RunCommand(ctx, "systemctl", "--user", "restart", "--no-block", quadlet.TraefikServiceName); rErr != nil {
					fmt.Fprintf(os.Stderr, "Warning: restarting traefik after pull: %v\n", rErr)
				}
			}
			return
		}

		idx := failures
		if idx >= len(backoffs) {
			idx = len(backoffs) - 1
		}
		delay := backoffs[idx]
		failures++

		nextAt := nowFn().Add(delay).UTC()
		r.recordPullFailure(ctx, err.Error(), nextAt)
		fmt.Fprintf(os.Stderr, "Warning: Traefik image pull failed: %v (retrying at %s)\n", err, nextAt.Format(time.RFC3339))

		select {
		case <-ctx.Done():
			return
		case <-r.pullWake:
		case <-afterFn(delay):
		}
	}
}

func (r *Reconciler) recordPullFailure(ctx context.Context, errMsg string, nextAt time.Time) {
	r.pullMu.Lock()
	r.pullLastErr = errMsg
	r.pullNextAt = nextAt
	r.pullMu.Unlock()
	if r.store != nil {
		_ = r.store.SetSetting(ctx, traefik.SettingPullError, errMsg)
		_ = r.store.SetSetting(ctx, traefik.SettingPullNextRetry, nextAt.Format(time.RFC3339))
	}
}

func (r *Reconciler) clearPullState(ctx context.Context) {
	r.pullMu.Lock()
	r.pullLastErr = ""
	r.pullNextAt = time.Time{}
	r.pullMu.Unlock()
	if r.store != nil {
		_ = r.store.SetSetting(ctx, traefik.SettingPullError, "")
		_ = r.store.SetSetting(ctx, traefik.SettingPullNextRetry, "")
	}
}

// PullAndRestartTraefik downloads a new Traefik image while the old Traefik still serves, then restarts
// it onto the image (TraefikRestartPending). Restarting first would leave nothing answering during the
// download (about 85 s on dermaga-vm).
func (r *Reconciler) PullAndRestartTraefik(ctx context.Context) error {
	if err := r.PullTraefikImage(ctx); err != nil {
		return err
	}
	if _, err := r.host.RunCommand(ctx, "systemctl", "--user", "restart", "--no-block", quadlet.TraefikServiceName); err != nil {
		return fmt.Errorf("restarting traefik: %w", err)
	}
	return nil
}

// parseContainerFilename parses app-<name>-r<num>.container.
func parseContainerFilename(fname string) (name.Unit, int, bool) {
	if !strings.HasPrefix(fname, name.AppPrefix) || !strings.HasSuffix(fname, ".container") {
		return "", 0, false
	}
	middle := strings.TrimSuffix(strings.TrimPrefix(fname, name.AppPrefix), ".container")
	rIdx := strings.LastIndex(middle, "-r")
	if rIdx == -1 {
		return "", 0, false
	}
	appName := middle[:rIdx]
	relStr := middle[rIdx+2:]
	relNum, err := strconv.Atoi(relStr)
	if err != nil || relNum < 1 {
		return "", 0, false
	}
	return name.Unit(appName), relNum, true
}

// wasLive reports whether a release served traffic before (previous or rolled back): one whose
// unit is still on disk lost its traffic just before the restart.
func (r *Reconciler) wasLive(ctx context.Context, unit name.Unit, release int) bool {
	app, err := r.store.GetAppByUnitName(ctx, unit)
	if err != nil {
		return false
	}
	d, err := r.store.FindDeploymentByRelease(ctx, app.ID, release)
	return err == nil && (d.Status == "inactive" || d.Status == "rolled_back")
}

// drainAndStop stops a release after DrainGrace in the background, with the cleanup the engine
// uses after a normal switch (unit and env file). WaitDrains waits for it.
func (r *Reconciler) drainAndStop(appName name.Unit, release int) {
	fmt.Printf("Draining %s r%d for %s before stopping it (it lost its traffic before the restart)\n", appName, release, r.cfg.DrainGrace)
	r.drains.Add(1)
	go func() {
		defer r.drains.Done()
		time.Sleep(r.cfg.DrainGrace)
		ctx := context.Background()
		_ = deploy.RemoveReleaseUnit(ctx, r.host, r.cfg.QuadletDir, r.cfg.EnvDir, appName, release)
		_, _ = r.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
		fmt.Printf("Stopped %s r%d after the drain\n", appName, release)
	}()
}

// WaitDrains blocks until every release drained by Reconcile is stopped (one-shot callers).
func (r *Reconciler) WaitDrains() { r.drains.Wait() }
