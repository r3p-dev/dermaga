// Package doctor runs the host health checks (DOC-1) and explains how to fix each failure.
// The installer runs them at the end (INST-11).
package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/crypto"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
	"dermaga/internal/update"
)

// MinPodmanVersion is the oldest Podman dermaga supports: Debian 13's, the only one tested.
const MinPodmanVersion = "5.4.2"

// commandTimeout bounds local host probes so an absent or stalled service cannot stall /api/server/status.
var commandTimeout = 5 * time.Second

// Status of one check.
type Status string

const (
	OK   Status = "ok"
	Warn Status = "warn"
	Fail Status = "fail"
)

// Result is the outcome of one check.
type Result struct {
	Name   string
	Status Status
	Detail string
	Fix    string // what to do when Status is not OK
}

// Checker runs the checks for one user through the host boundary.
type Checker struct {
	Host      host.Host
	Store     *store.Store     // optional; enables database-backed checks (TOTP, domains)
	MasterKey []byte           // optional; enables live GitHub App key check in Run
	GitHub    *github.Client   // optional; defaults to github.NewClient()
	DNSLookup access.DNSLookup // optional; defaults to system/override resolver
	User      string           // the Linux user dermaga runs as
	Home      string           // that user's home directory
}

// RunLocal executes fast local host checks (used by Dashboard DASH-3 without network calls).
func (c Checker) RunLocal(ctx context.Context) []Result {
	if c.Host == nil {
		return nil
	}
	log := c.traefikLog(ctx)
	env := c.daemonEnvMap(ctx)
	results := []Result{
		c.linger(),
		c.subIDs("/etc/subuid", "subuids"),
		c.subIDs("/etc/subgid", "subgids"),
		c.traefikSockets(ctx),
		c.podmanVersion(ctx),
		c.traefikRunning(ctx),
		c.traefikOwner(),
		c.traefikFileProviderWithLog(log),
		c.networkOnline(ctx),
		c.clockSynced(ctx),
		c.diskUsage(ctx),
		c.memory(),
		c.restartNeeded(),
		c.systemUnit(ctx, "firewall", "nftables.service", "only 80, 443 and SSH are open"),
		c.systemUnit(ctx, "fail2ban", "fail2ban.service", "blocks addresses that guess passwords"),
		c.systemUnit(ctx, "security updates", "apt-daily-upgrade.timer", "installed every day"),
		dnsResolverOverrideFromEnv(env),
		acmeCAOverrideFromEnv(env),
		releaseSourceOverrideFromEnv(env),
		c.traefikImage(ctx),
	}
	if c.Store != nil {
		results = append(results, c.totpStatus(ctx), c.githubLocalStatus(ctx), c.certificatesWithLog(ctx, log), c.capabilities(ctx), c.databaseBackups(ctx), c.ProjectNetworks(ctx))
	}
	return results
}

// Run executes all checks including network checks (DNS of all domains and GitHub reachability).
func (c Checker) Run(ctx context.Context) []Result {
	results := c.RunLocal(ctx)
	if c.Store != nil {
		results = append(results, c.domainsDNS(ctx))
		// Replace local-only github check with live reachability + key validation when MasterKey is available.
		for i := range results {
			if results[i].Name == "github" {
				results[i] = c.githubStatus(ctx)
				break
			}
		}
	}
	return results
}

// Failed reports whether any result is a failure.
func Failed(results []Result) bool {
	for _, r := range results {
		if r.Status == Fail {
			return true
		}
	}
	return false
}

func (c Checker) runBytes(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	return c.Host.RunCommand(ctx, name, args...)
}

func (c Checker) run(ctx context.Context, name string, args ...string) string {
	out, _ := c.runBytes(ctx, name, args...)
	return strings.TrimSpace(string(out))
}

func (c Checker) linger() Result {
	r := Result{Name: "lingering", Status: OK, Detail: "enabled for " + c.User}
	if _, err := c.Host.Stat("/var/lib/systemd/linger/" + c.User); err != nil {
		r.Status, r.Detail = Fail, "not enabled for "+c.User
		r.Fix = "Without lingering your apps stop when you log out. Run: sudo loginctl enable-linger " + c.User
	}
	return r
}

func (c Checker) subIDs(path, name string) Result {
	r := Result{Name: name, Status: Fail, Detail: "no range of at least 65536 for " + c.User + " in " + path,
		Fix: "Rootless Podman needs them. Re-run the installer, or add a line like " + c.User + ":100000:65536 to " + path}
	data, err := c.Host.ReadFile(path)
	if err != nil {
		return r
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) == 3 && f[0] == c.User {
			if n, err := strconv.Atoi(f[2]); err == nil && n >= 65536 {
				return Result{Name: name, Status: OK, Detail: line}
			}
		}
	}
	return r
}

func (c Checker) traefikSockets(ctx context.Context) Result {
	out := c.run(ctx, "systemctl", "--user", "is-active", "traefik-http.socket", "traefik-https.socket")
	if out == "active\nactive" {
		return Result{Name: "sockets", Status: OK, Detail: "traefik-http.socket and traefik-https.socket are listening on 80 and 443"}
	}
	return Result{Name: "sockets", Status: Fail, Detail: "traefik sockets: " + strings.ReplaceAll(out, "\n", ", "),
		Fix: "Run: systemctl --user status traefik-http.socket traefik-https.socket. Another program may hold port 80 or 443."}
}

func (c Checker) podmanVersion(ctx context.Context) Result {
	v := c.run(ctx, "podman", "version", "--format", "{{.Client.Version}}")
	if v != "" && !olderThan(v, MinPodmanVersion) {
		return Result{Name: "podman", Status: OK, Detail: "version " + v}
	}
	return Result{Name: "podman", Status: Fail, Detail: fmt.Sprintf("version %q, need %s or newer", v, MinPodmanVersion),
		Fix: "Install Debian 13's podman package: sudo apt-get install podman"}
}

func (c Checker) traefikPullDetail(ctx context.Context) (detail, fix string, ok bool) {
	if c.Store == nil {
		return "", "", false
	}
	pullErr, _ := c.Store.GetSetting(ctx, traefik.SettingPullError)
	if pullErr == "" {
		return "", "", false
	}
	nextRetry, _ := c.Store.GetSetting(ctx, traefik.SettingPullNextRetry)
	retryPart := "Retrying soon"
	if nextRetry != "" {
		retryPart = "Retrying at " + nextRetry
	}
	return fmt.Sprintf("Traefik image pull failed: %s. %s; check outbound access to registry-1.docker.io:443 or run `dermaga reconcile`.", pullErr, retryPart),
		"Check outbound access to registry-1.docker.io:443 or run `dermaga reconcile`.",
		true
}

func (c Checker) traefikRunning(ctx context.Context) Result {
	if out := c.run(ctx, "systemctl", "--user", "is-active", "traefik.service"); out != "active" {
		if detail, fix, ok := c.traefikPullDetail(ctx); ok {
			return Result{Name: "traefik", Status: Fail, Detail: detail, Fix: fix}
		}
		if _, err := c.runBytes(ctx, "podman", "image", "exists", traefik.Image); err != nil {
			return Result{Name: "traefik", Status: Fail,
				Detail: "traefik.service is " + out + " (Traefik image " + traefik.Image + " is not pulled yet)",
				Fix:    "Check outbound access to registry-1.docker.io:443 or run `dermaga reconcile`."}
		}
		return Result{Name: "traefik", Status: Fail, Detail: "traefik.service is " + out,
			Fix: "Run: journalctl --user -u traefik.service -n 50"}
	}
	return Result{Name: "traefik", Status: OK, Detail: "traefik.service is active"}
}

// traefikOwner warns when Traefik's unit, sockets or static config exist without dermaga's marker:
// the reconciler leaves them alone (DEC-17, DEC-18), so apps deployed in dermaga are not served.
func (c Checker) traefikOwner() Result {
	files := []struct{ path, name string }{
		{c.Home + "/.config/containers/systemd/" + quadlet.TraefikContainerFile, quadlet.TraefikContainerFile},
		{c.Home + "/.config/systemd/user/" + quadlet.TraefikHTTPSocketFile, quadlet.TraefikHTTPSocketFile},
		{c.Home + "/.config/systemd/user/" + quadlet.TraefikHTTPSSocketFile, quadlet.TraefikHTTPSSocketFile},
		{c.Home + "/.local/share/dermaga/traefik/traefik.yml", "traefik.yml"},
	}
	var foreign []string
	for _, f := range files {
		data, err := c.Host.ReadFile(f.path)
		if err != nil {
			continue // missing: the daemon writes it
		}
		first, _, _ := strings.Cut(string(data), "\n")
		if !quadlet.HasUnitMarker(string(data), f.name) && first != traefik.StaticMarker() {
			foreign = append(foreign, f.name)
		}
	}
	if len(foreign) == 0 {
		return Result{Name: "traefik owner", Status: OK, Detail: "dermaga manages Traefik's unit, sockets and static config"}
	}
	return Result{Name: "traefik owner", Status: Warn,
		Detail: "not written by dermaga, so left alone: " + strings.Join(foreign, ", ") + "; apps deployed in dermaga are not served by this Traefik",
		Fix:    "Moving from vps-setup.sh: follow https://github.com/r3p-dev/dermaga/blob/main/docs/MIGRATING-FROM-VPS-SETUP.md. Otherwise move these files aside and run: systemctl --user restart dermaga"}
}

// traefikLog returns the last 50 lines Traefik logged since it last started.
// When the user systemd bus is unavailable, journalctl --user is skipped to avoid scanning unrelated journals.
func (c Checker) traefikLog(ctx context.Context) []byte {
	out, err := c.runBytes(ctx, "systemctl", "--user", "show", "traefik.service", "-p", "InvocationID", "--value")
	if err != nil {
		return nil
	}
	inv := strings.TrimSpace(string(out))
	args := []string{"--user", "-u", "traefik.service", "-n", "50", "--no-pager", "--output=cat"}
	if inv != "" {
		args = append(args, "_SYSTEMD_INVOCATION_ID="+inv)
	}
	logOut, _ := c.runBytes(ctx, "journalctl", args...)
	return logOut
}

func (c Checker) traefikFileProviderWithLog(log []byte) Result {
	if errMsg := traefik.LastConfigError(log); errMsg != "" {
		return Result{
			Name:   "traefik file provider",
			Status: Fail,
			Detail: "file provider error: " + errMsg,
			Fix:    "Check ~/.local/share/dermaga/traefik/dynamic/ and run: journalctl --user -u traefik.service -n 50",
		}
	}
	return Result{Name: "traefik file provider", Status: OK, Detail: "no file provider errors logged"}
}

// networkOnline warns when network-online.target is inactive or took 5 s or more after boot.
func (c Checker) networkOnline(ctx context.Context) Result {
	state := c.run(ctx, "systemctl", "show", "-P", "ActiveState", "network-online.target")
	usec, _ := strconv.ParseInt(c.run(ctx, "systemctl", "show", "-P", "ActiveEnterTimestampMonotonic", "network-online.target"), 10, 64)
	took := time.Duration(usec) * time.Microsecond
	if state == "active" && took < 5*time.Second {
		return Result{Name: "network-online", Status: OK, Detail: fmt.Sprintf("active %.1fs after boot", took.Seconds())}
	}
	return Result{Name: "network-online", Status: Warn, Detail: fmt.Sprintf("state %s, %.1fs after boot", state, took.Seconds()),
		Fix: "Apps start without it, but other services may wait at boot. Re-run the installer to wire it into multi-user.target."}
}

func (c Checker) clockSynced(ctx context.Context) Result {
	if c.run(ctx, "timedatectl", "show", "-P", "NTPSynchronized") == "yes" {
		return Result{Name: "clock", Status: OK, Detail: "synchronised"}
	}
	return Result{Name: "clock", Status: Fail, Detail: "not synchronised",
		Fix: "TOTP codes and certificates need a correct clock. Run: timedatectl timesync-status"}
}

func (c Checker) diskUsage(ctx context.Context) Result {
	out := c.run(ctx, "df", "--output=pcent", c.Home)
	fields := strings.Fields(out) // "Use%" "12%"
	pct := -1
	if len(fields) == 2 {
		pct, _ = strconv.Atoi(strings.TrimSuffix(fields[1], "%"))
	}
	r := Result{Name: "disk", Status: OK, Detail: fmt.Sprintf("%d%% used", pct)}
	switch {
	case pct < 0:
		r.Status, r.Detail, r.Fix = Fail, "could not read disk usage of "+c.Home, "Run: df -h "+c.Home
	case pct >= 95:
		r.Status, r.Fix = Fail, "New builds are refused above 95%. Free space: podman system df"
	case pct >= 80: // deploy.DiskWarnPercent
		r.Status, r.Fix = Warn, "Free space soon: podman system df"
	}
	return r
}

// systemUnit warns when a protection that the installer turns on is off. Any user may ask for the state.
func (c Checker) systemUnit(ctx context.Context, name, unit, ok string) Result {
	state := c.run(ctx, "systemctl", "is-active", unit)
	if state == "active" {
		return Result{Name: name, Status: OK, Detail: ok}
	}
	return Result{Name: name, Status: Warn, Detail: unit + " is " + cmp.Or(state, "unknown"),
		Fix: "Run: sudo systemctl enable --now " + unit}
}

// RestartCheck names the check that a system update waits for a restart, which Debian marks with RestartFlag.
const (
	RestartCheck = "restart"
	RestartFlag  = "/var/run/reboot-required"
)

func (c Checker) restartNeeded() Result {
	if _, err := c.Host.Stat(RestartFlag); err != nil {
		return Result{Name: RestartCheck, Status: OK, Detail: "no system update waits for a restart"}
	}
	return Result{Name: RestartCheck, Status: Warn, Detail: "a system update waits for a restart",
		Fix: "The server restarts by itself at 04:00. Sooner: sudo reboot"}
}

// memory warns when less than a tenth of the memory is left.
func (c Checker) memory() Result {
	raw, err := c.Host.ReadFile("/proc/meminfo")
	var total, avail int
	for _, line := range strings.Split(string(raw), "\n") {
		_, _ = fmt.Sscanf(line, "MemTotal: %d", &total)
		_, _ = fmt.Sscanf(line, "MemAvailable: %d", &avail)
	}
	if err != nil || total == 0 {
		return Result{Name: "memory", Status: Warn, Detail: "could not read the memory in use", Fix: "Run: free -h"}
	}
	free := avail * 100 / total
	if free < 10 {
		return Result{Name: "memory", Status: Warn, Detail: fmt.Sprintf("only %d%% is free", free),
			Fix: "Give apps a lower limit, stop one, or take a larger server."}
	}
	return Result{Name: "memory", Status: OK, Detail: fmt.Sprintf("%d%% is free", free)}
}

func (c Checker) totpStatus(ctx context.Context) Result {
	hash, err := c.Store.GetSetting(ctx, auth.SettingAdminPassword)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Result{Name: "totp", Status: Warn, Detail: "could not read the admin password setting", Fix: "Check dermaga database permissions."}
	}
	if hash == "" {
		return Result{
			Name:   "totp",
			Status: Warn,
			Detail: "no admin password is set yet",
			Fix:    "Run: dermaga admin set-password (the panel answers on its domain only after this)",
		}
	}
	if !auth.IsTOTPEnabled(ctx, c.Store) {
		return Result{
			Name:   "totp",
			Status: Warn,
			Detail: "two-factor authentication is disabled",
			Fix:    "Enable TOTP in Settings -> Security to protect admin login.",
		}
	}
	return Result{Name: "totp", Status: OK, Detail: "two-factor authentication is enabled"}
}

func (c Checker) githubLocalStatus(ctx context.Context) Result {
	appID, err := c.Store.GetSetting(ctx, auth.SettingGitHubAppID)
	if err != nil || appID == "" {
		return Result{
			Name:   "github",
			Status: OK,
			Detail: "not connected (configure in Settings -> GitHub)",
		}
	}
	pemEnc, err := c.Store.GetSetting(ctx, "github_app_pem_encrypted")
	if err != nil || pemEnc == "" {
		return Result{
			Name:   "github",
			Status: Fail,
			Detail: "GitHub App key is missing",
			Fix:    "Disconnect and reconnect GitHub in Settings -> GitHub.",
		}
	}
	slug, _ := c.Store.GetSetting(ctx, "github_app_slug")
	return Result{
		Name:   "github",
		Status: OK,
		Detail: fmt.Sprintf("connected (%s, app_id=%s)", slug, appID),
	}
}

func (c Checker) githubStatus(ctx context.Context) Result {
	local := c.githubLocalStatus(ctx)
	if local.Status != OK || len(c.MasterKey) == 0 {
		return local
	}
	appIDStr, _ := c.Store.GetSetting(ctx, auth.SettingGitHubAppID)
	if appIDStr == "" {
		return local
	}
	appID, err := strconv.ParseInt(appIDStr, 10, 64)
	if err != nil {
		return Result{Name: "github", Status: Fail, Detail: "invalid GitHub App ID", Fix: "Reconnect GitHub in Settings -> GitHub."}
	}
	pemEnc, _ := c.Store.GetSetting(ctx, "github_app_pem_encrypted")
	pemBytes, err := crypto.Decrypt(c.MasterKey, "github_app_pem_encrypted", pemEnc)
	if err != nil {
		return Result{Name: "github", Status: Fail, Detail: "could not decrypt GitHub App key", Fix: "Check master.key or reconnect GitHub in Settings -> GitHub."}
	}
	gh := c.GitHub
	if gh == nil {
		gh = github.NewClient()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := gh.GetApp(reqCtx, appID, pemBytes)
	if err != nil {
		return Result{
			Name:   "github",
			Status: Fail,
			Detail: fmt.Sprintf("GitHub API check failed: %v", err),
			Fix:    "Verify outbound HTTPS to api.github.com and server clock, or reconnect GitHub in Settings -> GitHub.",
		}
	}
	return Result{
		Name:   "github",
		Status: OK,
		Detail: fmt.Sprintf("reachable (%s, app_id=%d)", info.Slug, info.ID),
	}
}

func (c Checker) domainsDNS(ctx context.Context) Result {
	serverIP, _ := c.Store.GetSetting(ctx, "ssh_address")
	var hosts []string
	for _, key := range []string{access.SettingPanelDomain, auth.SettingHookDomain} {
		if d, _ := c.Store.GetSetting(ctx, key); d != "" {
			hosts = append(hosts, d)
		}
	}
	if doms, err := c.Store.ListDomainHosts(ctx); err == nil {
		hosts = append(hosts, doms...)
	}
	if len(hosts) == 0 {
		return Result{Name: "domains dns", Status: OK, Detail: "no domains configured"}
	}
	if serverIP == "" {
		return Result{Name: "domains dns", Status: Warn, Detail: "server IP is not configured", Fix: "Re-run install-settings or check Settings -> Access."}
	}
	lookup := c.DNSLookup
	if lookup == nil {
		// the CLI lacks the daemon's drop-in, so the daemon's own setting wins
		lookup = access.LookupFor(cmp.Or(DaemonEnv(ctx, c.Host, access.ResolverEnv), os.Getenv(access.ResolverEnv)))
	}
	var bad []string
	for _, h := range hosts {
		res := access.CheckDomainDNS(ctx, h, serverIP, lookup)
		if !res.PointsHere() {
			bad = append(bad, h)
		}
	}
	if len(bad) > 0 {
		return Result{
			Name:   "domains dns",
			Status: Fail,
			Detail: fmt.Sprintf("DNS does not point to %s: %s", serverIP, strings.Join(bad, ", ")),
			Fix:    fmt.Sprintf("Point A/AAAA records for %s to %s.", strings.Join(bad, ", "), serverIP),
		}
	}
	return Result{Name: "domains dns", Status: OK, Detail: fmt.Sprintf("all %d domains point to %s", len(hosts), serverIP)}
}

// DaemonEnv returns a variable as dermaga.service sets it, or "": commands run from a shell lack the
// daemon's test drop-ins (DEC-44).
func DaemonEnv(ctx context.Context, h host.Host, name string) string {
	return daemonEnvMapHost(ctx, h)[name]
}

func daemonEnvMapHost(ctx context.Context, h host.Host) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	out, _ := h.RunCommand(ctx, "systemctl", "--user", "show", "dermaga.service", "-p", "Environment", "--value")
	env := make(map[string]string)
	for _, kv := range strings.Fields(string(out)) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	return env
}

func (c Checker) daemonEnvMap(ctx context.Context) map[string]string {
	return daemonEnvMapHost(ctx, c.Host)
}

// acmeCAOverrideFromEnv warns while Traefik's certificates come from the test-only authority (DEC-44).
func acmeCAOverrideFromEnv(env map[string]string) Result {
	if v := env[traefik.ACMECAEnv]; v != "" {
		return Result{Name: "acme ca", Status: Warn, Detail: "Certificates come from the test authority " + v + ", not Let's Encrypt",
			Fix: "This is for testing only. Remove the drop-in that sets " + traefik.ACMECAEnv + " from dermaga.service, then run: systemctl --user daemon-reload && systemctl --user restart dermaga"}
	}
	return Result{Name: "acme ca", Status: OK, Detail: "Certificates come from Let's Encrypt"}
}

// traefikImage warns while dermaga's Traefik still runs another image than the pinned one: the daemon
// downloads a new image before restarting Traefik, and a failed download leaves the old one running.
func (c Checker) traefikImage(ctx context.Context) Result {
	if c.traefikOwner().Status != OK {
		return Result{Name: "traefik image", Status: OK, Detail: "not checked: Traefik is managed by another tool"}
	}
	if detail, fix, ok := c.traefikPullDetail(ctx); ok {
		return Result{Name: "traefik image", Status: Warn, Detail: detail, Fix: fix}
	}
	running := c.run(ctx, "podman", "inspect", quadlet.TraefikContainerName, "--format", "{{.ImageName}}")
	if running == "" {
		return Result{Name: "traefik image", Status: Warn,
			Detail: "Traefik container is not created yet (waiting for " + traefik.Image + " image pull)",
			Fix:    "Check outbound access to registry-1.docker.io:443 or run `dermaga reconcile`."}
	}
	if !traefik.RunsPinnedImage(running) {
		return Result{Name: "traefik image", Status: Warn, Detail: "Traefik still runs " + running + ", not " + traefik.Image + " (the download of the new image is running or failed)",
			Fix: "Check outbound access to registry-1.docker.io:443 or run `dermaga reconcile`."}
	}
	return Result{Name: "traefik image", Status: OK, Detail: "Traefik runs the image this dermaga version pins"}
}

// dnsResolverOverrideFromEnv warns while the test-only DNS resolver is set for the daemon (DEC-44).
func dnsResolverOverrideFromEnv(env map[string]string) Result {
	if v := env[access.ResolverEnv]; v != "" {
		return Result{Name: "dns resolver", Status: Warn, Detail: "DNS checks use the test resolver " + v,
			Fix: "This is for testing only. Remove the drop-in that sets " + access.ResolverEnv + " from dermaga.service, then run: systemctl --user daemon-reload && systemctl --user restart dermaga"}
	}
	return Result{Name: "dns resolver", Status: OK, Detail: "DNS checks use the system resolver"}
}

// releaseSourceOverrideFromEnv warns while update checks use the test-only release source (like DEC-44).
func releaseSourceOverrideFromEnv(env map[string]string) Result {
	if v := env[update.ReleasesURLEnv]; v != "" {
		return Result{Name: "release source", Status: Warn, Detail: "Update checks use the test release source " + v,
			Fix: "This is for testing only. Remove the drop-in that sets " + update.ReleasesURLEnv + " from dermaga.service, then run: systemctl --user daemon-reload && systemctl --user restart dermaga"}
	}
	return Result{Name: "release source", Status: OK, Detail: "Update checks use the dermaga release page"}
}

// certificatesWithLog warns about certificates close to expiry that did not renew (TLS-4, DEC-41).
func (c Checker) certificatesWithLog(ctx context.Context, log []byte) Result {
	hosts, err := c.Store.ListDomainHosts(ctx)
	if err != nil {
		return Result{Name: "certificates", Status: Warn, Detail: "could not list the domains: " + err.Error()}
	}
	for _, key := range []string{access.SettingPanelDomain, auth.SettingHookDomain} {
		if d, _ := c.Store.GetSetting(ctx, key); d != "" {
			hosts = append(hosts, d)
		}
	}
	acme, _ := c.Host.ReadFile(c.Home + "/.local/share/dermaga/traefik/acme.json")
	certs, err := traefik.ReadCertificates(acme)
	if err != nil {
		return Result{Name: "certificates", Status: Warn, Detail: err.Error(), Fix: "Traefik writes acme.json itself; check that Traefik runs: systemctl --user status traefik.service"}
	}
	fix := "Traefik renews certificates by itself; when it cannot, check the domain's DNS and that port 80 is reachable. Run: journalctl --user -u traefik.service | grep -i acme"
	if expiring := traefik.ExpiringCertificates(certs, hosts, time.Now()); len(expiring) > 0 {
		return Result{Name: "certificates", Status: Warn, Detail: strings.Join(expiring, " "), Fix: fix}
	}
	// A renewal fails long before the expiry warning is due (Traefik renews at 30 of 90 days left); it
	// counts until acme.json holds a certificate issued after the error.
	renewals := traefik.RenewalErrors(log)
	var problems []string
	for _, h := range hosts {
		if e, ok := renewals[strings.ToLower(h)]; ok && !certs[strings.ToLower(h)].NotBefore.After(e.Time) {
			reason, _ := traefik.PlainReason(e.Detail)
			problems = append(problems, fmt.Sprintf("Renewing the certificate for %s failed: %s", h, reason))
		}
	}
	if msg := traefik.LastACMEError(log); msg != "" {
		problems = append(problems, "Traefik's certificate resolver reported an error: "+msg)
	}
	if len(problems) > 0 {
		return Result{Name: "certificates", Status: Warn, Detail: strings.Join(problems, " "), Fix: fix}
	}
	return Result{Name: "certificates", Status: OK, Detail: fmt.Sprintf("no certificate close to expiry (%d domains)", len(hosts))}
}

// olderThan compares dotted numeric versions such as 5.4.2.
func olderThan(v, min string) bool {
	a, b := strings.Split(v, "."), strings.Split(min, ".")
	for i := 0; i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x, _ = strconv.Atoi(strings.SplitN(a[i], "-", 2)[0])
		}
		y, _ = strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}

// Print writes results as plain lines; the installer shows this output as is.
func Print(results []Result) string {
	var b strings.Builder
	for _, r := range results {
		fmt.Fprintf(&b, "[%-4s] %-14s %s\n", strings.ToUpper(string(r.Status)), r.Name, r.Detail)
		if r.Status != OK && r.Fix != "" {
			fmt.Fprintf(&b, "       %-14s %s\n", "", r.Fix)
		}
	}
	return b.String()
}

func (c Checker) capabilities(ctx context.Context) Result {
	apps, err := c.Store.ListApps(ctx)
	if err != nil {
		return Result{Name: "capabilities", Status: Warn, Detail: fmt.Sprintf("could not inspect app capabilities: %v", err)}
	}
	var bad []string
	for _, a := range apps {
		if a.AddCapabilities == "" {
			continue
		}
		if extra := quadlet.NonAllowlistedCapabilities(strings.Split(a.AddCapabilities, ",")); len(extra) > 0 {
			bad = append(bad, fmt.Sprintf("%s (%s)", a.DisplayName, strings.Join(extra, ", ")))
		}
	}
	if len(bad) > 0 {
		return Result{
			Name:   "capabilities",
			Status: Warn,
			Detail: "apps use capabilities outside the allowlist: " + strings.Join(bad, "; "),
			Fix:    "Remove privileged capabilities in App -> Settings unless required.",
		}
	}
	return Result{Name: "capabilities", Status: OK, Detail: "all apps use allowlisted capabilities"}
}
