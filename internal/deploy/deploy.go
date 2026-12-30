package deploy

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"dermaga/internal/builder"
	"dermaga/internal/crypto"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// Config configures paths and runtime dependencies for the deployment Engine.
type Config struct {
	QuadletDir        string
	TraefikDynamicDir string
	EnvDir            string
	MirrorsDir        string
	BuildsDir         string
	BinaryPath        string
	MasterKey         []byte
	UploadsDir        string        // staging of resumable uploads, 0700 (VOL-9)
	PreRestoreDir     string        // the last pre-restore dump of each database, 0600 (DB-10)
	BackupsDir        string        // local database backups ("This server", v0.17.1), 0700
	UserUnitDir       string        // systemd user units: the timers of scheduled jobs (JOB-6)
	StabilityWindow   time.Duration // default 5s when health_type == "none"
	ProbeInterval     time.Duration // default 1s
	MeminfoPath       string        // default /proc/meminfo (memory check)
	DrainGrace        time.Duration // default 10s: old release keeps finishing requests (DEP-1)
	SwitchTimeout     time.Duration // default 30s per Traefik verification step
	RouteTimeout      time.Duration // default DefaultRouteTimeout: proof of a route change (APP-10)
	// VerifyRoute asks Traefik for host+path with the verify token (default: the netns probe to Traefik's verify entrypoint).
	VerifyRoute func(ctx context.Context, host, path, token string) (bool, error)
	// ACMEPath is Traefik's acme.json, read for certificate status (TLS-3, DEC-41).
	ACMEPath string
	// DNSMatches says whether a domain's DNS points to this server (TLS-2, DEC-38).
	DNSMatches func(ctx context.Context, domain string) bool
	// PanelCSP is the Content-Security-Policy of the embedded UI build, for 01-panel.yml (PNL-2).
	PanelCSP string
	// DatabaseReadyTimeout bounds how long a started database may take to answer (default 2 min).
	DatabaseReadyTimeout time.Duration
	// ReleaseCommandTimeout bounds one release command run (default 10 min).
	ReleaseCommandTimeout time.Duration
	// PullTimeout bounds one image pull (default 15 min).
	PullTimeout time.Duration
	// NetworkWatch is how long open connections are watched before a project leaves web (default 10 min).
	NetworkWatch time.Duration
	PullBackoffs []time.Duration  // optional override for image pull retry delays in tests
	Now          func() time.Time // default time.Now
	// Events receives non-blocking deploy and backup lifecycle notifications.
	Events EventSink
}

// Engine manages the single global build queue and deployment lifecycle (DEP-5–DEP-9).
type Engine struct {
	store   *store.Store
	host    host.Host
	gh      *github.Client
	builder *builder.Builder
	cfg     Config

	mu              sync.Mutex
	logSaveMu       sync.Mutex        // serializes log saves so an older snapshot never overwrites a newer one
	order           []string          // appID queue order
	pending         map[string]string // appID -> queued depID
	activeDepID     string
	activeAppID     string
	activeStop      context.CancelFunc
	cancelled       map[string]bool
	appLocks        map[string]chan struct{} // one release start, switch or route change per app at a time
	lockHolders     map[string]string        // app ID -> Lock* kind holding appLocks[app ID]
	loops           sync.WaitGroup           // the work of Start
	pushMu          sync.Mutex               // serializes HandlePush's duplicate check and enqueue
	envMu           sync.RWMutex             // held to write by a password change, to read from resolving a release's variables until they are stored
	envResolved     func()                   // tests only: runs between resolving and storing them
	baseCtx         context.Context          // daemon lifetime, for rollbacks that outlive the request
	wake            chan struct{}
	stopCh          chan struct{}
	dnsChecked      map[string]time.Time                   // domain ID -> last DNS check of a domain still waiting (DEC-38)
	lastSyncErr     map[string]string                      // app ID -> last route sync failure already in Activity
	ignoredThrottle map[pushIgnoreKey]ignoredThrottleState // throttles repeated push_ignored Activity entries
	runtimeMu       sync.Mutex
	restartEvents   map[string][]time.Time // unit -> timestamps of recent restart increases (5m window)
	lastNRestarts   map[string]int         // unit -> last observed cumulative NRestarts
	autoRestartAt   map[string]time.Time   // unit -> first observation of repeating SubState=auto-restart
	lastRestartAt   map[string]time.Time   // unit -> last time a restart increase was observed
	crashLoopAt     map[string]time.Time   // unit -> when crash loop was active (hysteresis resolve)
	eventMu         sync.Mutex
	events          EventSink
	statsMu         sync.Mutex
	statsCache      map[string]containerStats
	statsCacheAt    time.Time
	stderr          io.Writer // the daemon log
	imageWarnMu     sync.Mutex
	imageWarn       string                        // why the last image cleanup kept images it could not check
	bootPulls       map[string]context.CancelFunc // app ID -> PullAndStart's pull, cancelled by a deploy
	uploadWriting   map[string]bool               // upload ID -> a part is being written (VOL-9)
	restoreCancel   map[string]context.CancelFunc // upload ID -> Cancel of its running restore (DB-10)
	volumeDownloads map[string]bool               // volume ID -> being downloaded (VOL-10)
	jobRunning      map[string]bool               // job ID -> a run is going (JOB-3)
	downReasons     map[string]string             // appID -> reason when recreate self-heal failed
	globalMu        sync.Mutex                    // one server defaults change (00-global.yml) at a time
	netUpgrade      networkUpgrade
	panelMu         sync.Mutex // one panel route change (01-panel.yml) at a time
}

// What the test before going live uses when the app does not set its own times.
const (
	DefaultProbeIntervalSec = 1
	DefaultProbeTimeoutSec  = 5 // the default of "dermaga probe -timeout"
)

// DefaultPullTimeout bounds one image pull attempt; a slow connection needs minutes for PostgreSQL.
const DefaultPullTimeout = 15 * time.Minute

// NewEngine creates a deployment Engine.
func NewEngine(s *store.Store, h host.Host, gh *github.Client, b *builder.Builder, cfg Config) *Engine {
	if cfg.StabilityWindow <= 0 {
		cfg.StabilityWindow = 5 * time.Second
	}
	if cfg.ProbeInterval <= 0 {
		cfg.ProbeInterval = DefaultProbeIntervalSec * time.Second
	}
	if cfg.MeminfoPath == "" {
		cfg.MeminfoPath = "/proc/meminfo"
	}
	if cfg.DrainGrace <= 0 {
		cfg.DrainGrace = DefaultDrainGrace
	}
	if cfg.SwitchTimeout <= 0 {
		cfg.SwitchTimeout = 30 * time.Second
	}
	if cfg.DatabaseReadyTimeout <= 0 {
		cfg.DatabaseReadyTimeout = 2 * time.Minute
	}
	if cfg.PullTimeout <= 0 {
		cfg.PullTimeout = DefaultPullTimeout
	}
	if cfg.RouteTimeout <= 0 {
		cfg.RouteTimeout = DefaultRouteTimeout
	}
	e := &Engine{
		store:           s,
		host:            h,
		gh:              gh,
		builder:         b,
		cfg:             cfg,
		pending:         make(map[string]string),
		cancelled:       make(map[string]bool),
		appLocks:        make(map[string]chan struct{}),
		lockHolders:     make(map[string]string),
		dnsChecked:      make(map[string]time.Time),
		lastSyncErr:     make(map[string]string),
		ignoredThrottle: make(map[pushIgnoreKey]ignoredThrottleState),
		restartEvents:   make(map[string][]time.Time),
		lastNRestarts:   make(map[string]int),
		autoRestartAt:   make(map[string]time.Time),
		lastRestartAt:   make(map[string]time.Time),
		crashLoopAt:     make(map[string]time.Time),
		events:          cfg.Events,
		statsCache:      make(map[string]containerStats),
		stderr:          os.Stderr,
		bootPulls:       make(map[string]context.CancelFunc),
		uploadWriting:   make(map[string]bool),
		restoreCancel:   make(map[string]context.CancelFunc),
		volumeDownloads: make(map[string]bool),
		jobRunning:      make(map[string]bool),
		downReasons:     make(map[string]string),
		baseCtx:         context.Background(),
		wake:            make(chan struct{}, 1),
		stopCh:          make(chan struct{}),
	}
	if e.cfg.VerifyRoute == nil {
		e.cfg.VerifyRoute = e.verifyThroughTraefik
	}
	return e
}

// SetEventSink attaches or replaces the lifecycle event sink safely at runtime.
func (e *Engine) SetEventSink(sink EventSink) {
	e.eventMu.Lock()
	e.events = sink
	e.eventMu.Unlock()
}

func (e *Engine) eventSink() EventSink {
	e.eventMu.Lock()
	s := e.events
	e.eventMu.Unlock()
	return s
}

// IsAppDeploying reports whether appID currently has an active or queued deployment.
func (e *Engine) IsAppDeploying(appID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activeAppID == appID {
		return true
	}
	_, queued := e.pending[appID]
	return queued
}

// Logs returns the Builder's LogHub for live SSE streaming.
func (e *Engine) Logs() *builder.LogHub {
	return e.builder.Logs()
}

// Start recovers any in-flight deployments interrupted by a previous daemon crash/restart
// and launches the single-concurrency build worker.
func (e *Engine) Start(ctx context.Context) error {
	e.baseCtx = ctx
	if err := e.convertLegacySnapshots(ctx); err != nil {
		// Serving must not depend on it: those releases just cannot be rolled back to.
		fmt.Fprintf(os.Stderr, "Warning: converting pre-0005 release snapshots: %v\n", err)
	}
	failed, err := e.store.FailInFlightDeployments(ctx, "daemon restarted mid-deployment")
	if err != nil {
		return fmt.Errorf("failing interrupted deployments: %w", err)
	}
	// The reconciler already removed their units and env files; the image their own build tagged is
	// never used again. Not d.ImageRef: a rollback's points at the image of the release it restores.
	for _, d := range failed {
		if app, err := e.store.GetApp(ctx, d.AppID); err == nil {
			_, _ = e.host.RunCommand(ctx, "podman", "rmi", "--ignore", builder.ImageRef(app.UnitName, d.ReleaseNumber))
			reason := d.ErrorMessage
			if undone := e.undoCopy(ctx, app, &d); undone != "" {
				reason += ". " + undone
				_ = e.store.UpdateDeploymentStatus(ctx, d.ID, d.Status, reason, d.FinishedAt)
			}
			if sink := e.eventSink(); sink != nil {
				sink.OnDeployFailed(DeployEvent{
					AppID:         app.ID,
					AppName:       app.Name,
					ProjectID:     app.ProjectID,
					DeploymentID:  d.ID,
					ReleaseNumber: d.ReleaseNumber,
					Reason:        reason,
					LogTail:       e.maskedLogTail20(ctx, app, &d),
				})
			}
		}
	}
	// BuildsDir holds only scratch (source exports, Quadlet dry-runs) that a build removes when it
	// ends; a crash skips that, and nothing builds before the worker starts.
	if e.cfg.BuildsDir != "" {
		_ = e.host.RemoveAll(e.cfg.BuildsDir)
	}
	// Uploads, restores and job runs that were going when dermaga stopped did not finish.
	if failedUploads, err := e.store.FailInterruptedUploads(ctx); err == nil {
		for _, u := range failedUploads {
			_ = os.Remove(e.UploadPath(u.ID))
		}
	}
	_ = e.store.FailInterruptedRestores(ctx)
	_ = e.store.FailInterruptedJobRuns(ctx)
	e.SweepUploads(ctx)
	for _, loop := range []func(context.Context){e.settleDatabases, e.workerLoop, e.dailyCleanupLoop, e.uploadSweepLoop} {
		e.loops.Go(func() { loop(ctx) })
	}
	return nil
}

// Wait returns when the loops that Start began have ended, after its context was cancelled.
func (e *Engine) Wait() { e.loops.Wait() }

// Enqueue creates a new queued deployment for appID, superseding any existing queued
// deployment for the same app (DEP-5).
func (e *Engine) Enqueue(ctx context.Context, appID, trigger, commitHash, commitMsg, by string) (*store.Deployment, error) {
	pct, err := e.diskUsedPercentErr(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read disk usage for %s (%w); check that df works and the storage directory is accessible before deploying", e.storageTargetPath(), err)
	}
	if pct >= 95 {
		return nil, fmt.Errorf("%w (%d%%): new builds are refused while running apps keep serving; free space on the System page", ErrDiskFull, pct)
	}
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if app.Stopped() {
		return nil, ErrAppStopped
	}
	e.cancelBootPull(appID)

	if app.EnvVersionID == nil {
		return nil, errors.New("the app has no stored environment version")
	}

	pv, err := e.loadProjectEnvVersion(ctx, app.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("reading project environment version: %w", err)
	}
	dep, err := e.enqueueWithProjectEnv(ctx, app, trigger, commitHash, commitMsg, by, pv)
	if err != nil {
		return nil, err
	}
	return dep, nil
}

func (e *Engine) enqueueWithProjectEnv(ctx context.Context, app *store.App, trigger, commitHash, commitMsg, by string, pv *store.ProjectEnvVersion) (*store.Deployment, error) {
	e.envMu.RLock()
	defer e.envMu.RUnlock()
	env, linked, err := e.effectiveEnvWithProject(ctx, app, pv)
	if err != nil {
		return nil, fmt.Errorf("reading the app's environment: %w", err)
	}
	if e.envResolved != nil {
		e.envResolved()
	}
	var projectEnvVersionID *string
	if pv != nil {
		id := pv.ID
		projectEnvVersionID = &id
	}
	releaseEnv := ""
	if linked { // this release keeps its resolved database/project/reference variables for a rollback (DB-6, PRJ-8)
		if releaseEnv, err = SealEnvMap(e.cfg.MasterKey, "env_encrypted", env); err != nil {
			return nil, err
		}
	}

	depID := "dep_" + randomHex(12)
	dep := &store.Deployment{
		ID:                  depID,
		AppID:               app.ID,
		Status:              "queued",
		Trigger:             trigger,
		CommitHash:          commitHash,
		CommitMessage:       commitMsg,
		TriggeredBy:         by,
		EnvVersionID:        app.EnvVersionID,
		ProjectEnvVersionID: projectEnvVersionID,
		EnvEncrypted:        releaseEnv,
		RuntimeConfig:       RuntimeConfigOf(app).json(),
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	err = e.store.CreateDeploymentWithNextRelease(ctx, dep)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "foreign key") && projectEnvVersionID != nil {
		// The project env version we read was pruned before insert; re-read once and retry.
		// Reset dep.EnvVersionID to app.EnvVersionID because CreateDeploymentWithNextRelease mutates
		// dep.EnvVersionID to a row that was rolled back when the FK insert failed.
		pv2, rErr := e.loadProjectEnvVersion(ctx, app.ProjectID)
		if rErr != nil {
			return nil, fmt.Errorf("re-reading project environment version: %w", rErr)
		}
		env2, linked2, eErr := e.effectiveEnvWithProject(ctx, app, pv2)
		if eErr != nil {
			return nil, fmt.Errorf("re-reading the app's environment: %w", eErr)
		}
		dep.EnvVersionID = app.EnvVersionID
		dep.ProjectEnvVersionID = nil
		if pv2 != nil {
			id := pv2.ID
			dep.ProjectEnvVersionID = &id
		}
		dep.EnvEncrypted = ""
		if linked2 {
			if dep.EnvEncrypted, eErr = SealEnvMap(e.cfg.MasterKey, "env_encrypted", env2); eErr != nil {
				return nil, eErr
			}
		}
		err = e.store.CreateDeploymentWithNextRelease(ctx, dep)
	}
	if err != nil {
		return nil, fmt.Errorf("creating deployment: %w", err)
	}
	if oldDepID, exists := e.pending[app.ID]; exists {
		now := nowUTC()
		_ = e.store.UpdateDeploymentStatus(ctx, oldDepID, "superseded", "superseded by newer deployment", &now)
		e.pending[app.ID] = depID
	} else {
		e.pending[app.ID] = depID
		e.order = append(e.order, app.ID)
	}

	e.notifyWorker()
	return dep, nil
}

// Cancel cancels a queued or currently running deployment (DEP-6).
func (e *Engine) Cancel(ctx context.Context, depID string) error {
	e.mu.Lock()
	for appID, qDepID := range e.pending {
		if qDepID == depID {
			delete(e.pending, appID)
			e.mu.Unlock()
			now := nowUTC()
			if err := e.store.UpdateDeploymentStatus(ctx, depID, "cancelled", "cancelled by operator", &now); err != nil {
				return err
			}
			e.builder.Logs().Append(depID, "==> Deployment cancelled while queued")
			e.saveLogs(ctx, depID)
			e.builder.Logs().Finish(depID)
			return nil
		}
	}
	if e.activeDepID == depID && e.activeStop != nil {
		e.cancelled[depID] = true
		cancel := e.activeStop
		e.mu.Unlock()
		cancel()
		return nil
	}
	e.mu.Unlock()

	dep, err := e.store.GetDeployment(ctx, depID)
	if err != nil {
		return err
	}
	return fmt.Errorf("deployment %s is %s and cannot be cancelled", dep.ID, dep.Status)
}

func (e *Engine) notifyWorker() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) workerLoop(ctx context.Context) {
	for {
		depID := e.popNext()
		if depID == "" {
			select {
			case <-ctx.Done():
				return
			case <-e.stopCh:
				return
			case <-e.wake:
				continue
			}
		}
		e.runOne(ctx, depID)
	}
}

func (e *Engine) popNext() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for len(e.order) > 0 {
		appID := e.order[0]
		e.order = e.order[1:]
		if depID, ok := e.pending[appID]; ok {
			delete(e.pending, appID)
			return depID
		}
	}
	return ""
}

func (e *Engine) runOne(parentCtx context.Context, depID string) {
	dep, err := e.store.GetDeployment(parentCtx, depID)
	if err != nil {
		return
	}
	app, err := e.store.GetApp(parentCtx, dep.AppID)
	if err != nil {
		return
	}

	runCtx, cancel := context.WithCancel(parentCtx)
	e.mu.Lock()
	e.activeDepID = depID
	e.activeAppID = app.ID
	e.activeStop = cancel
	e.mu.Unlock()

	defer func() {
		cancel()
		e.mu.Lock()
		e.activeDepID = ""
		e.activeAppID = ""
		e.activeStop = nil
		delete(e.cancelled, depID)
		e.mu.Unlock()
	}()

	isCancelled := func() bool {
		e.mu.Lock()
		c := e.cancelled[depID]
		e.mu.Unlock()
		return c || errors.Is(runCtx.Err(), context.Canceled)
	}
	logf, stopLogs := e.releaseLogger(parentCtx, depID)
	defer stopLogs()
	fail := func(err error, imageRef string) {
		if imageRef == "" {
			imageRef = builder.ImageRef(app.UnitName, dep.ReleaseNumber)
		}
		e.failRelease(parentCtx, app, dep, err, imageRef, isCancelled())
	}

	// 1. Building
	_ = e.store.UpdateDeploymentStatus(parentCtx, depID, "building", "", nil)
	rc, err := ReleaseRuntimeConfig(app, dep)
	if err != nil {
		fail(err, "")
		return
	}
	e.planSteps(parentCtx, app, dep, rc)
	e.beginStep(parentCtx, dep, StepCode)
	// Refuse early instead of after a 20-minute build/pull; checked again right before the start.
	if err := e.requireMemory(rc.MemoryLimit); err != nil {
		fail(err, "")
		return
	}
	runtimeEnv, err := e.releaseEnv(parentCtx, dep)
	if err != nil {
		fail(err, "")
		return
	}

	var imageRef string
	if app.SourceType == store.SourceTypeImage {
		imageRef = app.ImageRef
		if app.ImageDigest != "" && !strings.Contains(imageRef, "@") {
			imageRef = imageRef + "@" + app.ImageDigest
		}
		if err := e.pullImageWithRetry(runCtx, imageRef, app.ImageDigest, logf); err != nil {
			fail(err, imageRef)
			return
		}
	} else {
		token, err := e.mintRepoToken(runCtx, app)
		if err != nil {
			fail(err, "")
			return
		}

		buildEnv, err := e.EffectiveBuildEnv(runCtx, app, dep.ProjectEnvVersionID)
		if err != nil {
			fail(err, "")
			return
		}
		commitRef := dep.CommitHash
		if commitRef == "" {
			commitRef = app.Branch
		}

		buildMem, _ := e.store.GetSetting(parentCtx, "build_memory_limit")
		if buildMem != "" {
			if err := builder.ValidateMemoryLimit(buildMem); err != nil {
				fail(err, "")
				return
			}
		}
		buildCPU, _ := e.store.GetSetting(parentCtx, "build_cpu_limit")
		var buildTimeout time.Duration
		if ts, err := e.store.GetSetting(parentCtx, "build_timeout_sec"); err == nil && ts != "" {
			parsed, err := builder.ValidateTimeoutSec(ts)
			if err != nil {
				fail(err, "")
				return
			}
			buildTimeout = parsed
		}

		imageRef, err = e.builder.Build(runCtx, builder.BuildRequest{
			AppName:           app.UnitName,
			RepoOwner:         app.RepoOwner,
			RepoName:          app.RepoName,
			CommitRef:         commitRef,
			ReleaseNumber:     dep.ReleaseNumber,
			DeploymentID:      depID,
			ContainerfilePath: app.ContainerfilePath,
			BuildContext:      app.BuildContext,
			InstallToken:      token,
			BuildEnv:          buildEnv,
			RuntimeSecrets:    SecretValues(runtimeEnv),
			Memory:            buildMem,
			CPUs:              buildCPU,
			Timeout:           buildTimeout,
			OnBuild:           func() { e.beginStep(parentCtx, dep, StepBuild) },
		})
		if err != nil {
			fail(err, "")
			return
		}
	}
	_ = e.store.SetDeploymentImageRef(parentCtx, depID, imageRef)

	// 2.–4. Start next to the live release, health check, switch (one release per app at a time).
	if err := e.lockAppWait(runCtx, app.ID, LockRelease); err != nil {
		fail(err, imageRef)
		return
	}
	fresh, err := e.store.GetApp(runCtx, app.ID)
	if err == nil && fresh.Stopped() { // stopped while it was building (RUN-4)
		err = ErrAppStopped
	}
	if err == nil { // read again under the lock: a password may have changed while it was building (DB-13)
		runtimeEnv, err = e.releaseEnv(runCtx, dep)
	}
	if err != nil {
		e.unlockApp(app.ID)
		fail(err, imageRef)
		return
	}
	app = fresh // the name may have changed too (APP-17)
	err = e.startAndSwitch(runCtx, app, dep, imageRef, rc, runtimeEnv, "inactive", logf)
	e.unlockApp(app.ID)
	if err != nil {
		fail(err, imageRef)
		return
	}
	e.beginStep(parentCtx, dep, "")
	e.finishLive(parentCtx, depID)
}

// releaseUnit is what writeReleaseUnit put on disk for a release.
type releaseUnit struct {
	spec    quadlet.ContainerSpec
	envFile string
	vols    []store.AppVolume
}

// writeReleaseUnit writes a release's env file, volume units and checked container unit, and reloads
// systemd. It starts nothing.
func (e *Engine) writeReleaseUnit(ctx context.Context, app *store.App, dep *store.Deployment, imageRef string, rc RuntimeConfig, env map[string]string) (releaseUnit, error) {
	var u releaseUnit
	var err error
	if len(env) > 0 {
		envData, err := FormatEnvFile(env)
		if err != nil {
			return u, err
		}
		u.envFile = EnvFilePath(e.cfg.EnvDir, app.UnitName, dep.ReleaseNumber)
		if err := e.host.WriteFileAtomic(u.envFile, envData, 0600); err != nil {
			return u, fmt.Errorf("writing env file: %w", err)
		}
	}

	u.vols, err = e.store.ListAppVolumes(ctx, app.ID)
	if err != nil {
		return u, fmt.Errorf("loading app volumes: %w", err)
	}
	if len(u.vols) > 0 {
		if err := e.ensureVolumeUnits(ctx, u.vols); err != nil {
			return u, err
		}
	}

	if err := e.ensureProjectNetwork(ctx, app.ProjectID); err != nil {
		return u, err
	}
	deps := make(map[string][]byte, len(u.vols)+1)
	netFile, netUnit, err := ProjectNetworkUnit(app.ProjectID)
	if err != nil {
		return u, err
	}
	deps[netFile] = netUnit
	for _, v := range u.vols {
		vBytes, err := quadlet.RenderVolume(quadlet.VolumeSpec{VolumeName: v.VolumeName})
		if err != nil {
			return u, fmt.Errorf("rendering volume unit %s: %w", v.VolumeName, err)
		}
		deps[name.VolumeQuadletFilename(v.VolumeName)] = vBytes
	}

	if rc.Command != nil {
		if _, err := quadlet.SplitCommand(*rc.Command); err != nil {
			return u, fmt.Errorf("start command: %w", err)
		}
	}
	if rc.ReleaseCommand != nil && strings.TrimSpace(*rc.ReleaseCommand) != "" {
		if _, err := quadlet.SplitCommand(*rc.ReleaseCommand); err != nil {
			return u, fmt.Errorf("release command: %w", err)
		}
	}
	u.spec = ContainerSpecFor(app, dep.ReleaseNumber, imageRef, rc, u.envFile)
	u.spec.Volumes = VolumeMounts(u.vols)
	unitBytes, err := quadlet.RenderContainer(u.spec)
	if err != nil {
		return u, fmt.Errorf("rendering quadlet unit: %w", err)
	}
	unitName := name.AppQuadletFilename(app.UnitName, dep.ReleaseNumber)
	dryDir := filepath.Join(e.cfg.BuildsDir, ".dryrun-"+dep.ID)
	defer func() { _ = e.host.RemoveAll(dryDir) }()
	if _, err := quadlet.NewDryRunValidator(e.host, "").ValidateUnitWithDeps(ctx, unitName, unitBytes, deps, dryDir); err != nil {
		return u, fmt.Errorf("quadlet dry-run failed: %w", err)
	}
	if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.QuadletDir, unitName), unitBytes, 0644); err != nil {
		return u, fmt.Errorf("writing quadlet unit: %w", err)
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return u, fmt.Errorf("systemd daemon-reload: %w", err)
	}
	return u, nil
}

// startAndSwitch starts a release next to the live one, waits until it is healthy and switches
// the route to it with proof through Traefik, then drains and stops the old release (DEP-1). Any
// error before the switch completes leaves the live release serving (DEP-2). The caller holds the
// app's lock. oldStatus is what the replaced release becomes ("inactive" or "rolled_back").
func (e *Engine) startAndSwitch(ctx context.Context, app *store.App, dep *store.Deployment, imageRef string, rc RuntimeConfig, env map[string]string, oldStatus string, logf func(string)) error {
	if err := e.requireMemory(rc.MemoryLimit); err != nil {
		return err
	}
	_ = e.store.UpdateDeploymentStatus(ctx, dep.ID, "starting", "", nil)
	logf(fmt.Sprintf("==> Starting release r%d", dep.ReleaseNumber))

	u, err := e.writeReleaseUnit(ctx, app, dep, imageRef, rc, env)
	if err != nil {
		return err
	}

	// Run release command before switching traffic (blue-green) or stopping the old release (recreate).
	if runsReleaseCommand(dep, rc) {
		e.beginStep(ctx, dep, StepPrepare)
		if err := e.runReleaseCommand(ctx, app, dep, u.spec, rc, imageRef, u.envFile, logf); err != nil {
			return err
		}
	}

	e.beginStep(ctx, dep, StepTest)
	if len(u.vols) > 0 || app.InternalOnly { // NET-2: no route to verify a blue-green switch through
		return e.recreateAndSwitch(ctx, app, dep, rc, oldStatus, logf)
	}

	serviceName := name.AppServiceName(app.UnitName, dep.ReleaseNumber)
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "start", serviceName); err != nil {
		return fmt.Errorf("starting container service: %w", err)
	}

	_ = e.store.UpdateDeploymentStatus(ctx, dep.ID, "probing", "", nil)
	if err := e.waitHealthy(ctx, app, dep, rc, serviceName); err != nil {
		return err
	}

	fresh, err := e.store.GetApp(ctx, app.ID)
	if err != nil {
		return err
	}
	e.beginStep(ctx, dep, StepLive)
	if fresh.ActiveReleaseID == nil { // first deploy: nothing to switch from (DEP-3)
		if _, _, err := e.writeRoute(ctx, fresh, dep.ReleaseNumber, rc.Port, nil); err != nil {
			return err
		}
		return e.store.FinishSwitch(ctx, app.ID, dep.ID, "", "")
	}
	live, err := e.store.GetDeployment(ctx, *fresh.ActiveReleaseID)
	if err != nil {
		return fmt.Errorf("loading the live release: %w", err)
	}
	liveRC, err := ReleaseRuntimeConfig(fresh, live)
	if err != nil {
		return err
	}

	// From here on a cancel or a closed request must not cut the switch halfway.
	sctx := context.WithoutCancel(ctx)
	_ = e.store.UpdateDeploymentStatus(sctx, dep.ID, "switching", "", nil)
	if err := e.switchTraffic(sctx, fresh, live.ReleaseNumber, liveRC.Port, dep.ReleaseNumber, rc.Port, logf); err != nil {
		return err
	}
	if err := e.store.FinishSwitch(sctx, app.ID, dep.ID, live.ID, oldStatus); err != nil {
		return err
	}
	e.beginStep(sctx, dep, StepTidy)
	logf(fmt.Sprintf("==> Draining r%d for %s before stopping it", live.ReleaseNumber, e.cfg.DrainGrace))
	time.Sleep(e.cfg.DrainGrace)
	e.stopRelease(sctx, app.UnitName, live.ReleaseNumber)
	e.clearAppDown(app.ID)
	e.applyRetention(sctx, fresh, dep.ID)
	e.postDeployCleanup(sctx, app.ID)
	return nil
}

// recreateAndSwitch deploys an app with named volumes using the recreate strategy (VOL-7).
// The old unit is stopped before starting the candidate, but its unit/env files are kept until
// the candidate becomes active so a failure can self-heal by restarting the previous release.
func (e *Engine) recreateAndSwitch(ctx context.Context, app *store.App, dep *store.Deployment, rc RuntimeConfig, oldStatus string, logf func(string)) error {
	fresh, err := e.store.GetApp(ctx, app.ID)
	if err != nil {
		return err
	}
	var live *store.Deployment
	var liveRC RuntimeConfig
	if fresh.ActiveReleaseID != nil {
		live, err = e.store.GetDeployment(ctx, *fresh.ActiveReleaseID)
		if err != nil {
			return fmt.Errorf("loading the live release: %w", err)
		}
		liveRC, err = ReleaseRuntimeConfig(fresh, live)
		if err != nil {
			return err
		}
	}

	sctx := context.WithoutCancel(ctx)
	if live != nil {
		logf(fmt.Sprintf("==> Recreate: draining r%d for %s before stopping it", live.ReleaseNumber, e.cfg.DrainGrace))
		time.Sleep(e.cfg.DrainGrace)
		liveService := name.AppServiceName(app.UnitName, live.ReleaseNumber)
		_, _ = e.host.RunCommand(sctx, "systemctl", "--user", "stop", liveService)
	}

	selfHeal := func(stepErr error) error {
		e.cleanupCandidate(app, dep.ReleaseNumber, "")
		if live == nil {
			return stepErr
		}
		logf(fmt.Sprintf("==> Self-heal: restarting previous release r%d", live.ReleaseNumber))
		liveService := name.AppServiceName(app.UnitName, live.ReleaseNumber)
		if _, healErr := e.host.RunCommand(sctx, "systemctl", "--user", "start", liveService); healErr != nil {
			downReason := fmt.Sprintf("recreate failed (%v) and self-heal of r%d failed (%v)", stepErr, live.ReleaseNumber, healErr)
			logf("==> CRITICAL: " + downReason)
			e.setAppDown(app.ID, downReason)
			_ = e.store.RecordAudit(sctx, "daemon", "system", "recreate_self_heal_failed", downReason, &app.ID, nil)
			return fmt.Errorf("%s", downReason)
		}
		if _, _, routeErr := e.writeRoute(sctx, fresh, live.ReleaseNumber, liveRC.Port, nil); routeErr != nil {
			downReason := fmt.Sprintf("recreate failed (%v) and restoring route for r%d failed (%v)", stepErr, live.ReleaseNumber, routeErr)
			logf("==> CRITICAL: " + downReason)
			e.setAppDown(app.ID, downReason)
			_ = e.store.RecordAudit(sctx, "daemon", "system", "recreate_self_heal_failed", downReason, &app.ID, nil)
			return fmt.Errorf("%s", downReason)
		}
		e.clearAppDown(app.ID)
		logf(fmt.Sprintf("==> Self-heal succeeded: r%d is serving again", live.ReleaseNumber))
		return stepErr
	}

	serviceName := name.AppServiceName(app.UnitName, dep.ReleaseNumber)
	if _, err := e.host.RunCommand(sctx, "systemctl", "--user", "start", serviceName); err != nil {
		return selfHeal(fmt.Errorf("starting container service: %w", err))
	}

	_ = e.store.UpdateDeploymentStatus(sctx, dep.ID, "probing", "", nil)
	if err := e.waitHealthy(sctx, app, dep, rc, serviceName); err != nil {
		return selfHeal(err)
	}

	e.beginStep(sctx, dep, StepLive)
	if live == nil {
		if _, _, err := e.writeRoute(sctx, fresh, dep.ReleaseNumber, rc.Port, nil); err != nil {
			return selfHeal(err)
		}
		if err := e.store.FinishSwitch(sctx, app.ID, dep.ID, "", ""); err != nil {
			return selfHeal(err)
		}
		e.clearAppDown(app.ID)
		e.applyRetention(sctx, fresh, dep.ID)
		e.postDeployCleanup(sctx, app.ID)
		return nil
	}

	_ = e.store.UpdateDeploymentStatus(sctx, dep.ID, "switching", "", nil)
	if fresh.InternalOnly {
		if _, _, err := e.writeRoute(sctx, fresh, dep.ReleaseNumber, rc.Port, nil); err != nil { // removes any route (NET-2)
			return selfHeal(err)
		}
	} else if err := e.switchTraffic(sctx, fresh, live.ReleaseNumber, liveRC.Port, dep.ReleaseNumber, rc.Port, logf); err != nil {
		return selfHeal(err)
	}
	if err := e.store.FinishSwitch(sctx, app.ID, dep.ID, live.ID, oldStatus); err != nil {
		return selfHeal(err)
	}

	e.beginStep(sctx, dep, StepTidy)
	// Only delete the old unit/env file after the new release is active.
	_ = RemoveReleaseUnit(sctx, e.host, e.cfg.QuadletDir, e.cfg.EnvDir, app.UnitName, live.ReleaseNumber)
	_, _ = e.host.RunCommand(sctx, "systemctl", "--user", "daemon-reload")
	e.clearAppDown(app.ID)
	e.applyRetention(sctx, fresh, dep.ID)
	e.postDeployCleanup(sctx, app.ID)
	return nil
}

func (e *Engine) setAppDown(appID, reason string) {
	e.runtimeMu.Lock()
	e.downReasons[appID] = reason
	e.runtimeMu.Unlock()
}

func (e *Engine) clearAppDown(appID string) {
	e.runtimeMu.Lock()
	delete(e.downReasons, appID)
	e.runtimeMu.Unlock()
}

func (e *Engine) appDownReason(appID string) string {
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()
	return e.downReasons[appID]
}

// saveLogs writes a release's log so far to the DB.
func (e *Engine) saveLogs(ctx context.Context, depID string) {
	e.logSaveMu.Lock()
	defer e.logSaveMu.Unlock()
	_ = e.store.SetDeploymentBuildLogs(context.WithoutCancel(ctx), depID, e.builder.Logs().Snapshot(depID))
}

// releaseLogger returns the stage logger of a running release: each "==>" line is saved at once
// and build output in between every 2 s, so a release adopted after a crash keeps its log up to
// the crash point (DEP-10). stop ends the periodic save.
func (e *Engine) releaseLogger(ctx context.Context, depID string) (logf func(string), stop func()) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		last := ""
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if cur := e.builder.Logs().Snapshot(depID); cur != last {
					last = cur
					e.saveLogs(ctx, depID)
				}
			}
		}
	}()
	return func(line string) {
		e.builder.Logs().Append(depID, line)
		e.saveLogs(ctx, depID)
	}, func() { close(done) }
}

const maxNotifyLogLines = 20

// maskAndTail masks secrets on the full text FIRST so multi-line secrets (such as PEM private
// keys) split across the line-count boundary cannot leak in clear text, then keeps at most the
// last maxLines lines.
func maskAndTail(raw string, secrets []string, maxLines int) string {
	masked := builder.NewMasker(secrets).MaskString(raw)
	if masked == "" || maxLines <= 0 {
		return ""
	}
	lines := strings.Split(masked, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

// maskedLogTail20 returns at most the last 20 lines of build/startup logs for dep, masked with
// app and project secrets (including runtime and build env vars) BEFORE cutting to 20 lines.
func (e *Engine) maskedLogTail20(ctx context.Context, app *store.App, dep *store.Deployment) string {
	var parts []string
	if dep != nil {
		build := cmp.Or(strings.TrimSpace(e.builder.Logs().Snapshot(dep.ID)), strings.TrimSpace(dep.BuildLogs))
		if build != "" {
			parts = append(parts, builder.StripLogTimes(build)) // a time inside a multi-line secret would hide it from the masker
		}
		if strings.TrimSpace(dep.StartupLogs) != "" {
			parts = append(parts, strings.TrimSpace(dep.StartupLogs))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	combined := strings.Join(parts, "\n")
	return maskAndTail(combined, e.AppLogSecrets(context.WithoutCancel(ctx), app, dep), maxNotifyLogLines)
}

func (e *Engine) finishLive(ctx context.Context, depID string) {
	e.builder.Logs().Append(depID, "==> Deployment is live")
	e.saveLogs(ctx, depID)
	e.builder.Logs().Finish(depID)
	if sink := e.eventSink(); sink != nil {
		if dep, err := e.store.GetDeployment(ctx, depID); err == nil {
			if app, err := e.store.GetApp(ctx, dep.AppID); err == nil {
				sink.OnDeploySucceeded(DeployEvent{
					AppID:         app.ID,
					AppName:       app.Name,
					ProjectID:     app.ProjectID,
					DeploymentID:  dep.ID,
					ReleaseNumber: dep.ReleaseNumber,
				})
			}
		}
	}
}

const (
	maxStartupLogLines       = 200
	maxStartupLogBytes       = 64 * 1024
	defaultReleaseCmdTimeout = 10 * time.Minute
)

// capAndMaskStartupLogs masks secrets and keeps at most the last 200 lines and 64 KiB.
func capAndMaskStartupLogs(raw string, secrets []string) string {
	masked := builder.NewMasker(secrets).MaskString(raw)
	if masked == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(masked, "\n"), "\n")
	if len(lines) > maxStartupLogLines {
		lines = lines[len(lines)-maxStartupLogLines:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxStartupLogBytes {
		out = out[len(out)-maxStartupLogBytes:]
	}
	return out
}

// runReleaseCommand runs an app's one-off release command container with the new image,
// release env file, and same network(s) as the app, with NO volumes mounted.
func (e *Engine) runReleaseCommand(ctx context.Context, app *store.App, dep *store.Deployment, spec quadlet.ContainerSpec, rc RuntimeConfig, imageRef, envFile string, logf func(string)) error {
	args, err := quadlet.SplitCommand(*rc.ReleaseCommand)
	if err != nil {
		return fmt.Errorf("release command: %w", err)
	}
	containerName := fmt.Sprintf("app-%s-r%d-release", app.UnitName, dep.ReleaseNumber)
	timeout := e.cfg.ReleaseCommandTimeout
	if timeout <= 0 {
		timeout = defaultReleaseCmdTimeout
	}
	logf(fmt.Sprintf("==> Running release command in %s (timeout %s + up to %s to stop, no volumes mounted)", containerName, timeout, host.InterruptGrace))

	pidsLimit := quadlet.EffectivePidsLimit(spec.Limits.PidsLimit)
	podmanArgs := []string{
		"run", "--rm",
		"--name", containerName,
		"--pids-limit=" + strconv.Itoa(pidsLimit),
		"--label", "dermaga.managed=true",
		"--label", "dermaga.app=" + string(app.UnitName),
		"--label", "dermaga.release=" + strconv.Itoa(dep.ReleaseNumber),
		"--label", "dermaga.kind=release-command",
	}
	for _, j := range spec.Networks { // without its names: the app itself answers to them
		if j.Name != name.BridgeNetworkName() || app.ProjectNetwork == store.NetworkShared {
			podmanArgs = append(podmanArgs, "--network", j.Name)
		}
	}
	if spec.Limits.Memory != "" {
		podmanArgs = append(podmanArgs, "--memory="+spec.Limits.Memory)
	}
	if spec.Limits.CPUs != "" {
		podmanArgs = append(podmanArgs, "--cpus="+spec.Limits.CPUs)
	}
	if envFile != "" {
		podmanArgs = append(podmanArgs, "--env-file", envFile)
	}
	podmanArgs = append(podmanArgs, imageRef)
	podmanArgs = append(podmanArgs, args...)

	var outBuf bytes.Buffer
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	runErr := e.host.RunInterruptible(rctx, nil, &outBuf, "podman", podmanArgs...)
	// Always clean up if a timeout or error left the named container around.
	if runErr != nil {
		rmCtx, rmCancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		// RunInterruptible already gave the process InterruptGrace (10 s) to handle SIGTERM.
		_, _ = e.host.RunCommand(rmCtx, "podman", "rm", "-f", "--time=0", containerName)
		rmCancel()
	}

	secrets := e.AppLogSecrets(ctx, app, dep)
	captured := capAndMaskStartupLogs(outBuf.String(), secrets)
	if captured != "" {
		for _, line := range strings.Split(captured, "\n") {
			logf("[release] " + line)
		}
	}
	if runErr != nil {
		if captured != "" {
			dep.StartupLogs = captured
			_ = e.store.SetDeploymentStartupLogs(context.WithoutCancel(ctx), dep.ID, captured)
		}
		if errors.Is(rctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("release command timed out after %s", timeout)
		}
		return fmt.Errorf("release command failed: %w", runErr)
	}
	logf("==> Release command succeeded")
	return nil
}

// failRelease removes a candidate that never went live and records why (DEP-2, DEP-3, DEP-6).
// imageRef "" keeps the image (a rollback reuses an image that stays retained).
func (e *Engine) failRelease(ctx context.Context, app *store.App, dep *store.Deployment, err error, imageRef string, cancelled bool) {
	if !cancelled && dep.StartupLogs == "" {
		serviceName := name.AppServiceName(app.UnitName, dep.ReleaseNumber)
		jctx, jcancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		jout, jerr := e.host.RunCommand(jctx, "journalctl", "--user", "-u", serviceName, "-n", strconv.Itoa(maxStartupLogLines), "--no-pager")
		jcancel()
		if jerr == nil && len(bytes.TrimSpace(jout)) > 0 {
			captured := capAndMaskStartupLogs(string(jout), e.AppLogSecrets(context.WithoutCancel(ctx), app, dep))
			if captured != "" {
				dep.StartupLogs = captured
				_ = e.store.SetDeploymentStartupLogs(context.WithoutCancel(ctx), dep.ID, captured)
			}
		}
	}
	e.cleanupCandidate(app, dep.ReleaseNumber, imageRef)
	if fresh, gErr := e.store.GetApp(ctx, app.ID); gErr == nil && fresh.ActiveReleaseID == nil {
		_ = e.host.Remove(filepath.Join(e.cfg.TraefikDynamicDir, name.AppDynamicFilename(app.UnitName)))
	}
	now := nowUTC()
	status, msg := "failed", err.Error()
	if undone := e.undoCopy(ctx, app, dep); undone != "" {
		msg += ". " + undone
	}
	if cancelled {
		status, msg = "cancelled", "cancelled by operator"
		e.builder.Logs().Append(dep.ID, "==> Deployment cancelled; candidate resources cleaned up")
	} else {
		e.builder.Logs().Append(dep.ID, "==> Deployment failed: "+msg)
	}
	e.saveLogs(ctx, dep.ID)
	_ = e.store.UpdateDeploymentStatus(ctx, dep.ID, status, msg, &now)
	if !cancelled {
		e.auditFailedRelease(ctx, app, dep)
		if sink := e.eventSink(); sink != nil {
			secrets := e.AppLogSecrets(context.WithoutCancel(ctx), app, dep)
			maskedReason := builder.NewMasker(secrets).MaskString(msg)
			sink.OnDeployFailed(DeployEvent{
				AppID:         app.ID,
				AppName:       app.Name,
				ProjectID:     app.ProjectID,
				DeploymentID:  dep.ID,
				ReleaseNumber: dep.ReleaseNumber,
				Reason:        maskedReason,
				LogTail:       e.maskedLogTail20(ctx, app, dep),
			})
		}
	}
	e.builder.Logs().Finish(dep.ID)
}

// auditFailedRelease records a version that did not go online, under whoever started it. The reason stays
// out: it can hold a value of a secret variable.
func (e *Engine) auditFailedRelease(ctx context.Context, app *store.App, dep *store.Deployment) {
	origin, details := "panel", map[string]any{"deployment_id": dep.ID, "outcome": "first"}
	if dep.Trigger == "push" {
		origin, details["message"], details["pushed_by"] = "webhook", dep.CommitMessage, dep.TriggeredBy
	}
	if fresh, err := e.store.GetApp(ctx, app.ID); err == nil && fresh.ActiveReleaseID != nil {
		details["outcome"] = "kept"
	}
	_ = e.store.RecordAudit(context.WithoutCancel(ctx), origin, "admin", "deploy_failed",
		fmt.Sprintf("Release r%d of %s failed", dep.ReleaseNumber, app.Name), &app.ID, details)
}

// Rollback starts the retained release targetID again from its image and environment version,
// next to the live release, and switches to it (DEP-4). No rebuild; refused while the app builds.
func (e *Engine) Rollback(ctx context.Context, appID, targetID, by string) (*store.Deployment, error) {
	if e.deployPending(appID) {
		return nil, ErrBuildRunning
	}
	if err := e.tryLockApp(appID, LockRollback); err != nil {
		return nil, err
	}
	dep, err := e.rollbackLocked(ctx, appID, targetID, by)
	if err != nil {
		e.unlockApp(appID)
	}
	return dep, err
}

func (e *Engine) rollbackLocked(ctx context.Context, appID, targetID, by string) (*store.Deployment, error) {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if app.Stopped() {
		return nil, ErrAppStopped
	}
	if app.ActiveReleaseID == nil {
		return nil, errors.New("this app has no live release to roll back from")
	}
	deps, err := e.store.ListDeploymentsByApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	var target *store.Deployment
	for _, d := range RetainedSet(deps, *app.ActiveReleaseID) {
		if d.ID == targetID && d.ID != *app.ActiveReleaseID {
			target = &d
		}
	}
	if target == nil {
		return nil, fmt.Errorf("only the last %d releases that were live can be rolled back to", RetainedReleases)
	}
	return e.restoreRelease(ctx, app, target, "rollback", by, nil)
}

// TriggerCopy is a new release from the live one's image, environment and settings: a fresh copy, or
// a rename (APP-17).
const TriggerCopy = "copy"

// restoreRelease starts target's image, environment and settings as a new release and switches to it,
// without a build. The caller holds the app's lock, which is released when the release is live or has
// failed; on an error here the caller still holds it. renamedFrom is the name to put back when the
// copy of a rename fails, else "".
func (e *Engine) restoreRelease(ctx context.Context, app *store.App, target *store.Deployment, trigger, by string, change func(*RuntimeConfig, *store.Deployment)) (*store.Deployment, error) {
	if target.EnvVersionID == nil || target.ImageRef == "" {
		return nil, fmt.Errorf("r%d has no stored environment or image to start again", target.ReleaseNumber)
	}
	rc, err := ReleaseRuntimeConfig(app, target)
	if err != nil {
		return nil, err
	}
	rc.RenamedFrom, rc.RenamedTo, rc.Moved = "", "", nil // target may itself be the copy of an earlier rename or move

	e.cancelBootPull(app.ID)
	dep := &store.Deployment{
		ID:                  "dep_" + randomHex(12),
		AppID:               app.ID,
		Status:              "starting",
		Trigger:             trigger,
		TriggeredBy:         by,
		CommitHash:          target.CommitHash,
		CommitMessage:       target.CommitMessage,
		EnvVersionID:        target.EnvVersionID,
		ProjectEnvVersionID: target.ProjectEnvVersionID, // record only; runtime values come from target.EnvVersionID
		SourceDeploymentID:  &target.ID,
		ImageRef:            target.ImageRef,
	}
	if change != nil {
		change(&rc, dep)
	}
	dep.RuntimeConfig = rc.json()
	e.mu.Lock()
	err = e.store.CreateDeploymentWithNextRelease(ctx, dep)
	e.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("creating deployment: %w", err)
	}
	e.planSteps(ctx, app, dep, rc)
	oldStatus, what := "rolled_back", fmt.Sprintf("Rolling back to r%d", target.ReleaseNumber)
	if trigger == TriggerCopy {
		oldStatus, what = "inactive", fmt.Sprintf("Starting a fresh copy of r%d", target.ReleaseNumber)
	}
	go func() {
		defer e.unlockApp(app.ID)
		bctx := e.baseCtx
		logf, stopLogs := e.releaseLogger(bctx, dep.ID)
		defer stopLogs()
		logf(fmt.Sprintf("==> %s: image %s, its environment and settings (no rebuild)", what, target.ImageRef))
		var err error
		if app.SourceType == store.SourceTypeImage || strings.Contains(dep.ImageRef, "@sha256:") {
			if _, existsErr := e.host.RunCommand(bctx, "podman", "image", "exists", dep.ImageRef); existsErr != nil {
				logf(fmt.Sprintf("==> Image %s not found locally; re-pulling by digest", dep.ImageRef))
				var expectedDigest string
				if idx := strings.Index(dep.ImageRef, "@"); idx >= 0 {
					expectedDigest = dep.ImageRef[idx+1:]
				}
				err = e.pullImageWithRetry(bctx, dep.ImageRef, expectedDigest, logf)
			}
		}
		var env map[string]string
		if err == nil {
			env, err = e.releaseEnv(bctx, dep)
		}
		if err == nil {
			err = e.startAndSwitch(bctx, app, dep, dep.ImageRef, rc, env, oldStatus, logf)
		}
		if err != nil {
			e.failRelease(bctx, app, dep, err, "", false)
			return
		}
		if app.Moved { // started after a move: from here on it is an ordinary app again
			if err := errors.Join(e.store.SetAppDesiredState(bctx, app.ID, store.StateRunning), e.store.ClearMoved(bctx, app.ID)); err != nil {
				fmt.Fprintf(e.stderr, "Warning: %s: saving that it runs: %v\n", app.Name, err)
			}
		}
		e.beginStep(bctx, dep, "")
		e.finishLive(bctx, dep.ID)
	}()
	return dep, nil
}

func (e *Engine) waitHealthy(ctx context.Context, app *store.App, dep *store.Deployment, rc RuntimeConfig, serviceName string) error {
	timeout := time.Duration(rc.HealthTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	interval := e.cfg.ProbeInterval
	if rc.HealthIntervalSec > 0 {
		interval = time.Duration(rc.HealthIntervalSec) * time.Second
	}
	deadline := time.Now().Add(timeout)

	switch rc.HealthType {
	case "none":
		if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", serviceName); err != nil {
			return fmt.Errorf("container failed to stay running: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.cfg.StabilityWindow):
		}
		if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", serviceName); err != nil {
			return fmt.Errorf("container exited during stability window: %w", err)
		}
		return nil

	case "cmd":
		for {
			if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", serviceName); err == nil {
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("container health command timed out after %s", timeout)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(interval):
			}
		}

	default: // "http"
		healthPath := "/"
		if rc.HealthPath != nil && *rc.HealthPath != "" {
			healthPath = *rc.HealthPath
		}
		if !strings.HasPrefix(healthPath, "/") {
			healthPath = "/" + healthPath
		}
		probeURL := fmt.Sprintf("http://%s:%d%s", name.AppContainerName(app.UnitName, dep.ReleaseNumber), rc.Port, healthPath)
		needed := rc.HealthConsecutive
		if needed <= 0 {
			needed = 3
		}
		probe := []string{"unshare", "--rootless-netns", e.cfg.BinaryPath, "probe"}
		if rc.HealthTryTimeoutSec > 0 {
			probe = append(probe, "-timeout", fmt.Sprintf("%ds", rc.HealthTryTimeoutSec))
		}
		if dns := e.networkDNS(ctx, app.ProjectID); dns != "" {
			probe = append(probe, "-dns", dns)
		}
		probe = append(probe, probeURL)
		consecutive := 0
		tries := max(1, int(timeout/interval))
		for n := 1; ; n++ {
			try := min(n, tries) // the time limit can leave room for one more
			e.setTestTry(ctx, dep, try, tries)
			out, err := e.host.RunCommand(ctx, "podman", probe...)
			if err == nil {
				consecutive++
				if consecutive >= needed {
					return nil
				}
			} else {
				consecutive = 0
				answer := "no answer yet"
				if code, ok := strings.CutPrefix(string(out), "HTTP "); ok {
					answer = fmt.Sprintf("answered %.3s", code)
				}
				e.builder.Logs().Append(dep.ID, fmt.Sprintf("==> Health check GET %s · attempt %d of %d · %s", healthPath, try, tries, answer))
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("HTTP health check %s timed out after %s", healthPath, timeout)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(interval):
			}
		}
	}
}

func (e *Engine) cleanupCandidate(app *store.App, relNum int, imageRef string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	unitPath := filepath.Join(e.cfg.QuadletDir, name.AppQuadletFilename(app.UnitName, relNum))
	if _, err := e.host.Stat(unitPath); err == nil {
		_ = RemoveReleaseUnit(ctx, e.host, e.cfg.QuadletDir, e.cfg.EnvDir, app.UnitName, relNum)
		_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
	}
	if imageRef == "" {
		return
	}
	inUse, err := e.isImageInUse(ctx, app.ID, relNum, imageRef)
	e.noteImageCheck(err)
	if !inUse {
		_, _ = e.host.RunCommand(ctx, "podman", "rmi", "--ignore", imageRef)
	}
}

// isImageInUse reports whether imageRef is referenced by any active, in-flight, or retained
// release across all apps, or by any running container on the host (by image ID).
// Fails safe (returns true with the error) on any store or host inspection error.
func (e *Engine) isImageInUse(ctx context.Context, excludeAppID string, excludeRel int, imageRef string) (bool, error) {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return true, fmt.Errorf("listing apps: %w", err)
	}
	for _, a := range apps {
		deps, err := e.store.ListDeploymentsByApp(ctx, a.ID)
		if err != nil {
			return true, fmt.Errorf("listing the releases of %s: %w", a.Name, err)
		}
		activeID := ""
		if a.ActiveReleaseID != nil {
			activeID = *a.ActiveReleaseID
		}
		retained := make(map[string]bool)
		for _, r := range RetainedSet(deps, activeID) {
			retained[r.ID] = true
		}
		for _, d := range deps {
			if a.ID == excludeAppID && d.ReleaseNumber == excludeRel {
				continue
			}
			if d.ImageRef != imageRef {
				continue
			}
			if d.ID == activeID || retained[d.ID] {
				return true, nil
			}
			switch d.Status {
			case "queued", "building", "starting", "probing", "switching":
				return true, nil
			}
		}
	}

	// A database's image stays, also while the database is stopped (DB-8).
	dbs, err := e.store.ListDatabases(ctx)
	if err != nil {
		return true, fmt.Errorf("listing databases: %w", err)
	}
	for _, d := range dbs {
		if strings.HasSuffix(imageRef, "@"+d.ImageDigest) { // podman keeps one name per digest, whatever the tag
			return true, nil
		}
	}

	// without --no-trunc Podman 5.4.2 fails on a container that has no image (hook-relay)
	psOut, err := e.host.RunCommand(ctx, "podman", "ps", "--no-trunc", "--format", "{{.ImageID}}")
	if err != nil {
		return true, commandError("podman ps", psOut, err)
	}
	var runningIDs []string
	for _, line := range strings.Split(strings.TrimSpace(string(psOut)), "\n") {
		id := strings.TrimPrefix(strings.TrimSpace(line), "sha256:")
		if len(id) >= 12 {
			runningIDs = append(runningIDs, id)
		}
	}
	if len(runningIDs) == 0 {
		return false, nil
	}

	inspOut, err := e.host.RunCommand(ctx, "podman", "image", "inspect", "--format", "{{.Id}}", imageRef)
	if err != nil {
		return true, commandError("podman image inspect "+imageRef, inspOut, err)
	}
	targetID := strings.TrimPrefix(strings.TrimSpace(string(inspOut)), "sha256:")
	if len(targetID) < 12 {
		return false, nil
	}
	for _, rid := range runningIDs {
		if strings.HasPrefix(targetID, rid) || strings.HasPrefix(rid, targetID) {
			return true, nil
		}
	}
	return false, nil
}

// commandError names a failed command with the first line it printed.
func commandError(cmd string, out []byte, err error) error {
	if line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n"); line != "" {
		return fmt.Errorf("%s: %w: %s", cmd, err, line)
	}
	return fmt.Errorf("%s: %w", cmd, err)
}

// noteImageCheck ends a cleanup run that checked images: a failed check kept them, so the daemon
// log says so once per run and the Server page shows it until a run checks cleanly.
func (e *Engine) noteImageCheck(err error) {
	e.imageWarnMu.Lock()
	defer e.imageWarnMu.Unlock()
	if err == nil {
		e.imageWarn = ""
		return
	}
	e.imageWarn = fmt.Sprintf("The image cleanup at %s kept images it could not check: %v", time.Now().UTC().Format(time.RFC3339), err)
	fmt.Fprintf(e.stderr, "Warning: image cleanup kept images it could not check: %v\n", err)
}

// ImageCleanupWarning says why the last image cleanup kept images, or "" when it could check them.
func (e *Engine) ImageCleanupWarning() string {
	e.imageWarnMu.Lock()
	defer e.imageWarnMu.Unlock()
	return e.imageWarn
}

func (e *Engine) mintRepoToken(ctx context.Context, app *store.App) (string, error) {
	if e.gh == nil {
		return "", errors.New("GitHub client is not configured")
	}
	appIDStr, err := e.store.GetSetting(ctx, "github_app_id")
	if err != nil || appIDStr == "" {
		return "", errors.New("GitHub is not connected")
	}
	appID, err := strconv.ParseInt(appIDStr, 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid github_app_id: %w", err)
	}
	pemSealed, err := e.store.GetSetting(ctx, "github_app_pem_encrypted")
	if err != nil || pemSealed == "" {
		return "", errors.New("GitHub App private key is missing")
	}
	pemBytes, err := crypto.Decrypt(e.cfg.MasterKey, "github_app_pem_encrypted", pemSealed)
	if err != nil {
		return "", fmt.Errorf("decrypting GitHub App key: %w", err)
	}
	fullName := app.RepoOwner + "/" + app.RepoName
	repoRec, err := e.store.GetGitHubRepositoryByFullName(ctx, fullName)
	if err != nil {
		return "", fmt.Errorf("repository %s is not accessible to the GitHub App: %w", fullName, err)
	}
	token, _, err := e.gh.CreateInstallationToken(ctx, appID, pemBytes, repoRec.InstallationID, []string{app.RepoName})
	if err != nil {
		return "", fmt.Errorf("minting installation token: %w", err)
	}
	return token, nil
}

// RemoveApp stops and removes all containers, units, images, Traefik routes, env files,
// bare mirror, and database rows for an app (APP-9).
// RemoveApp deletes an app while keeping its volumes intact on disk (VOL-6).
func (e *Engine) RemoveApp(ctx context.Context, appID string) error {
	return e.RemoveAppWithOptions(ctx, appID, false)
}

// RemoveAppWithOptions deletes an app and optionally deletes its attached volumes (VOL-6).
func (e *Engine) RemoveAppWithOptions(ctx context.Context, appID string, deleteVolumes bool) error {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return err
	}
	var attachedVols []store.AppVolume
	if deleteVolumes {
		attachedVols, _ = e.store.ListAppVolumes(ctx, appID)
	}

	e.mu.Lock()
	if qDepID, ok := e.pending[appID]; ok {
		delete(e.pending, appID)
		now := nowUTC()
		_ = e.store.UpdateDeploymentStatus(ctx, qDepID, "cancelled", "app removed", &now)
		e.builder.Logs().Finish(qDepID)
	}
	if e.activeAppID == appID && e.activeStop != nil {
		e.cancelled[e.activeDepID] = true
		e.activeStop()
	}
	e.mu.Unlock()

	// The route goes first and the release drains, as after a switch: another router for the same
	// host (dermaga migrate bridge, or a new app) then takes over without requests to a stopped container.
	if err := e.host.Remove(e.routePath(app.UnitName)); err == nil {
		select {
		case <-ctx.Done():
		case <-time.After(e.cfg.DrainGrace):
		}
	}
	deps, _ := e.store.ListDeploymentsByApp(ctx, appID)
	var images []string
	for _, d := range deps {
		img := d.ImageRef
		if img == "" {
			img = builder.ImageRef(app.UnitName, d.ReleaseNumber)
		}
		if !slices.Contains(images, img) {
			images = append(images, img)
		}
		e.cleanupCandidate(app, d.ReleaseNumber, "")
		e.builder.Logs().Delete(d.ID)
	}
	_ = e.host.RemoveAll(filepath.Join(e.cfg.MirrorsDir, string(app.UnitName)+".git"))
	_ = e.host.RemoveAll(filepath.Join(e.cfg.BuildsDir, string(app.UnitName))) // the builder leaves the empty per-app folder

	e.removeAppJobs(ctx, appID)
	if err := e.store.DeleteApp(ctx, appID); err != nil {
		return err
	}
	// Only now: the releases of an image app share one image, so while the app exists its live
	// release keeps that image in use.
	var checkErr error
	for _, img := range images {
		inUse, err := e.isImageInUse(ctx, "", 0, img)
		if checkErr == nil {
			checkErr = err
		}
		if !inUse {
			_, _ = e.host.RunCommand(ctx, "podman", "rmi", "--ignore", img)
		}
	}
	if len(images) > 0 {
		e.noteImageCheck(checkErr)
	}
	if deleteVolumes {
		for _, v := range attachedVols {
			_ = e.DeleteVolume(ctx, v.VolumeID)
		}
	}
	return nil
}

// DeleteVolume removes a detached volume's Quadlet unit, Podman volume, and DB record (VOL-4).
func (e *Engine) DeleteVolume(ctx context.Context, volumeID string) error {
	vol, err := e.store.GetVolume(ctx, volumeID)
	if err != nil {
		return err
	}
	if err := e.store.DeleteVolume(ctx, volumeID); err != nil {
		return err
	}
	_ = e.host.Remove(filepath.Join(e.cfg.QuadletDir, name.VolumeQuadletFilename(vol.Name)))
	// Stop the Quadlet volume unit before daemon-reload: RemainAfterExit leaves it marked
	// active (exited), which would turn a later `start` for a recreated same-name volume into a no-op.
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "stop", name.VolumeServiceName(vol.Name))
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "reset-failed", name.VolumeServiceName(vol.Name))
	_, _ = e.host.RunCommand(ctx, "podman", "volume", "rm", "-f", name.VolumePodmanName(vol.Name))
	return nil
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
