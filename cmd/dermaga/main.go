// Package main is the entry point for dermaga.
package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/builder"
	"dermaga/internal/config"
	"dermaga/internal/crypto"
	"dermaga/internal/deploy"
	"dermaga/internal/doctor"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/migrate"
	"dermaga/internal/notify"
	"dermaga/internal/picture"
	"dermaga/internal/reconciler"
	"dermaga/internal/server"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
	"dermaga/internal/update"
	"dermaga/internal/webhook"
)

// Version and Commit are set at build time via -ldflags.
// Default "dev" indicates a non-release build fallback.
var (
	Version = "dev"
	Commit  = "unknown"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]
	store.BinaryVersion = Version // names the database backup taken before a migration (UPD-3)

	var err error
	switch cmd {
	case "daemon":
		err = runDaemon(args)
	case "admin":
		err = runAdmin(args, os.Stdin)
	case "panel":
		err = runPanel(args)
	case "doctor":
		err = runDoctor()
	case "install-settings":
		err = runInstallSettings(args)
	case "reconcile":
		err = runReconcile(args)
	case "update":
		err = runUpdate(args)
	case "migrate":
		err = runMigrate(args)
	case "version", "--version", "-v":
		fmt.Printf("dermaga version %s (commit %s)\n", Version, Commit)
	case "hook-relay":
		err = runHookRelay(args)
	case "probe":
		err = runProbe(args)
	case "check-domain":
		err = checkDomain(os.Stdout, args, nil)
	case "install-state":
		err = runInstallState(os.Stdout, args)
	case "volume-extract":
		err = runVolumeExtract(os.Stdout, args)
	case "job":
		err = runJob(args)
	case "backup":
		err = runBackup(args)
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Printf(`dermaga - autonomous server platform and web panel (version %s)

Usage:
  dermaga <command> [arguments]

Commands:
  daemon               Run the long-running dermaga daemon and panel listener
  admin set-password   Set or reset the admin password (recovery)
  admin totp disable   Disable TOTP two-factor authentication (recovery)
  panel                Show the panel address and the laptop command for SSH
  reconcile            Reconcile live units and routing configuration
  doctor               Run the host health checks
  update rollback      Go back to the previous version, with its database backup when needed
  migrate bridge       Moving from vps-setup.sh: serve its running app containers through dermaga's
                       Traefik until each app moves (docs/MIGRATING-FROM-VPS-SETUP.md); run it again
                       after removing an old app, and the file goes when none is left
  version              Print version information

Internal Helpers:
  hook-relay           Forward TCP webhook traffic to local Unix domain socket
  probe                Perform internal HTTP health probe via custom DNS
  install-settings     Record the SSH address, port, login key and panel domain (used by the installer)
  install-state        Say whether an admin password and a panel domain exist, and which app serves --domain (used by the installer)
  check-domain         Check that a domain's DNS points to this server (used by the installer)
  volume-extract       Unpack an uploaded file into a volume (run by the daemon in podman unshare)
  job run <id>         Start a run of a scheduled job (run by the job's systemd timer)
  update apply         Install a verified binary and restore the previous one if it fails (used by
                       the panel's update and the installer)
`, Version)
}

func runDaemon(args []string) error {
	paths := config.ResolvePaths()

	fs := flag.NewFlagSet("daemon", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:7070", "Address to listen for HTTP panel access")
	dbPath := fs.String("db", paths.DBPath, "Path to SQLite database")
	keyPath := fs.String("key", paths.KeyPath, "Path to master encryption key")
	sockPath := fs.String("socket", paths.DaemonSock, "Path to recovery Unix domain socket")
	_ = fs.Parse(args)

	// SEC-1: Refuse to run as root
	if err := server.EnsureNonRoot(); err != nil {
		return err
	}

	if err := config.EnsureDirs(paths); err != nil {
		return fmt.Errorf("ensuring directories: %w", err)
	}

	fmt.Printf("Starting dermaga daemon (version %s, commit %s)...\n", Version, Commit)

	// Open database and run migrations first so we can check for existing encrypted secrets
	// before generating a new master key.
	st, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer st.Close()

	hasSecrets, err := st.HasEncryptedSecrets(context.Background())
	if err != nil {
		return fmt.Errorf("checking encrypted secrets: %w", err)
	}
	masterKey, err := crypto.EnsureMasterKey(*keyPath, hasSecrets)
	if err != nil {
		return fmt.Errorf("loading master key: %w", err)
	}

	// DEP-10: Self-healing startup reconciliation
	execPath, _ := os.Executable()
	realHost := host.NewRealHost()
	rec := reconciler.New(realHost, st, reconciler.Config{
		QuadletDir:         paths.QuadletDir,
		TraefikDynamicDir:  paths.TraefikDynamicDir,
		EnvDir:             paths.EnvDir,
		MasterKey:          masterKey,
		UserUnitDir:        paths.UserUnitDir,
		TraefikDir:         paths.TraefikDir,
		HookRelayRootfsDir: filepath.Join(filepath.Dir(*dbPath), "hook-relay-rootfs"),
		BinaryPath:         execPath,
		SocketDir:          paths.SocketDir,
		ACMECAServer:       os.Getenv(traefik.ACMECAEnv),
	})
	if v := os.Getenv(traefik.ACMECAEnv); v != "" {
		fmt.Printf("Warning: Traefik's certificates come from the test authority %s (%s)\n", v, traefik.ACMECAEnv)
	}
	recReport, err := rec.Reconcile(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: startup reconciliation encountered error: %v\n", err)
	} else {
		for _, line := range reconcileSummary(recReport) {
			fmt.Println(line)
		}
	}

	daemonCtx, daemonCancel := context.WithCancel(context.Background())
	defer daemonCancel()
	if recReport != nil && (recReport.TraefikRestartPending || recReport.TraefikForeign) {
		rec.StartTraefikPull(daemonCtx, recReport.TraefikRestartPending)
	}

	ghClient := github.NewClient()
	bld := builder.New(realHost, builder.BuildConfig{
		MirrorsDir: paths.MirrorsDir,
		BuildsDir:  paths.BuildsDir,
	}, nil)
	// DEC-44: a test drop-in may point DNS checks at a test resolver; doctor warns while it is set.
	dnsLookup := access.LookupFor(os.Getenv(access.ResolverEnv))
	if dnsLookup != nil {
		fmt.Printf("Warning: DNS checks use the test resolver %s (%s)\n", os.Getenv(access.ResolverEnv), access.ResolverEnv)
	}
	eventBuf := server.NewEventBuffer()
	depEng := deploy.NewEngine(st, realHost, ghClient, bld, deploy.Config{
		QuadletDir:        paths.QuadletDir,
		TraefikDynamicDir: paths.TraefikDynamicDir,
		EnvDir:            paths.EnvDir,
		MirrorsDir:        paths.MirrorsDir,
		BuildsDir:         paths.BuildsDir,
		BinaryPath:        execPath,
		MasterKey:         masterKey,
		UploadsDir:        paths.UploadsDir,
		PreRestoreDir:     paths.PreRestoreDir,
		BackupsDir:        paths.BackupsDir,
		UserUnitDir:       paths.UserUnitDir,
		ACMEPath:          filepath.Join(paths.TraefikDir, "acme.json"),
		PanelCSP:          server.PanelCSP(),
		Events:            eventBuf,
		DNSMatches: func(ctx context.Context, domain string) bool {
			serverIP, _ := st.GetSetting(ctx, access.SettingAddress)
			return access.CheckDomainDNS(ctx, domain, serverIP, dnsLookup).PointsHere()
		},
	})
	if interrupted, err := st.FailRunningBackupRuns(daemonCtx); err != nil {
		fmt.Printf("Warning: could not clean up interrupted backup runs: %v\n", err)
	} else {
		for _, r := range interrupted {
			dbName, projID := r.DatabaseID, ""
			if db, dbErr := st.GetDatabase(daemonCtx, r.DatabaseID); dbErr == nil && db != nil {
				dbName = db.Name
				projID = db.ProjectID
			}
			eventBuf.OnBackupFailed(deploy.BackupEvent{
				DatabaseID:   r.DatabaseID,
				DatabaseName: dbName,
				ProjectID:    projID,
				RunID:        r.ID,
				Trigger:      r.Trigger,
			})
		}
	}
	if err := depEng.Start(daemonCtx); err != nil {
		return fmt.Errorf("starting deployment engine: %w", err)
	}
	go depEng.RunDomainWatcher(daemonCtx) // DNS gate, failed orders, outdated routes (DEC-38)
	if recReport != nil {
		for _, m := range recReport.LiveImagesMissing {
			fmt.Printf("Pulling the missing image of %s before starting it: %s\n", m.Service, m.ImageRef)
			go func() { _ = depEng.PullAndStart(daemonCtx, m.AppID, m.DeploymentID, m.ImageRef) }()
		}
	}

	upd, err := newUpdateManager(st, realHost, depEng, execPath, *dbPath)
	if err != nil {
		return err
	}
	upd.SetContext(daemonCtx)
	upd.RemoveStale(daemonCtx)
	upd.ImportResult(daemonCtx)
	if r := (doctor.Checker{Host: realHost, Store: st}).ProjectNetworks(daemonCtx); r.Status == doctor.Fail {
		fmt.Printf("Warning: project networks: %s. %s\n", r.Detail, r.Fix)
	}
	depEng.UpgradeNetworks(daemonCtx, upd.Settled)

	hookSrv := webhook.New(webhook.Config{
		Store:     st,
		MasterKey: masterKey,
		OnPush:    depEng.HandlePush, // APP-8: push-to-deploy
	})

	srv, notifier, stopMonitor, err := wireDaemonServer(daemonCtx, server.Config{
		ListenAddr:      *addr,
		SocketPath:      *sockPath,
		PanelSocketPath: paths.PanelSock,
		Hooks:           hookSrv.Handler(),
		Store:           st,
		Reconciler:      rec,
		Deploy:          depEng,
		Host:            realHost,
		DNSLookup:       dnsLookup,
		GitHub:          ghClient,
		MasterKey:       masterKey,
		Version:         Version,
		Commit:          Commit,
		Updates:         upd,
		PicturesDir:     paths.PicturesDir,
		Pictures:        picture.NewFetcher(os.Getenv(picture.TraefikEnv)),
	}, eventBuf, nil, nil)
	if err != nil {
		return fmt.Errorf("initializing server: %w", err)
	}
	shutdownNotifications := func() {
		stopMonitor()    // monitor first
		notifier.Close() // then dispatcher (bounded)
	}

	// Record daemon startup in audit log
	_ = st.RecordAudit(context.Background(), "daemon", "system", "daemon_start",
		fmt.Sprintf("Daemon started (version %s, commit %s)", Version, Commit), nil, nil)

	// Signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	errChan := make(chan error, 1)
	go func() {
		fmt.Printf("Panel listening on http://%s (local only)\n", *addr)
		if *sockPath != "" {
			fmt.Printf("Recovery socket listening on %s (0600)\n", *sockPath)
		}
		fmt.Printf("Public panel socket on %s (0600; answers once an admin password exists)\n", paths.PanelSock)
		errChan <- srv.Start()
	}()

	select {
	case sig := <-sigChan:
		fmt.Printf("\nReceived signal %v, shutting down gracefully...\n", sig)
		shutdownNotifications()
		return srv.Close()
	case err := <-errChan:
		shutdownNotifications()
		if err != nil && !strings.Contains(err.Error(), "Server closed") {
			return err
		}
		return nil
	}
}

// wireDaemonServer is the single production constructor path used by runDaemon (and tested
// directly): it starts the notification dispatcher, attaches buffered deploy/backup events
// (including FailInFlightDeployments emitted during depEng.Start), and starts the 60s monitor.
func wireDaemonServer(
	ctx context.Context,
	cfg server.Config,
	eventBuf *server.EventBuffer,
	webhookSender *notify.WebhookSender,
	emailSender *notify.EmailSender,
) (*server.Server, *notify.Dispatcher, func(), error) {
	notifier := notify.NewDispatcher(ctx, webhookSender, emailSender, server.NewNotificationFailHandler(cfg.Store))
	cfg.Notifier = notifier
	srv, err := server.NewServer(cfg)
	if err != nil {
		notifier.Close()
		return nil, nil, nil, err
	}
	if eventBuf != nil {
		eventBuf.Attach(srv)
	}
	monitorCtx, monitorCancel := context.WithCancel(ctx)
	srv.StartNotificationMonitor(monitorCtx)
	stopMonitor := func() {
		monitorCancel()
		srv.StopNotificationMonitor()
	}
	return srv, notifier, stopMonitor, nil
}

func readPassword(in io.Reader) (string, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Print("Enter new admin password: ")
		passBytes, err := term.ReadPassword(int(f.Fd()))
		fmt.Println()
		if err != nil {
			return "", fmt.Errorf("reading password: %w", err)
		}
		password := strings.TrimRight(string(passBytes), "\r\n")
		if password == "" {
			return "", errors.New("password cannot be empty")
		}

		fmt.Print("Confirm password: ")
		confirmBytes, err := term.ReadPassword(int(f.Fd()))
		fmt.Println()
		if err != nil {
			return "", fmt.Errorf("reading confirmation: %w", err)
		}
		confirm := strings.TrimRight(string(confirmBytes), "\r\n")
		if password != confirm {
			return "", errors.New("passwords do not match")
		}
		return password, nil
	}

	// Non-TTY / piped input: read one line from stdin
	reader := bufio.NewReader(in)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", fmt.Errorf("reading password from stdin: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")
	if password == "" {
		return "", errors.New("password cannot be empty")
	}
	return password, nil
}

func runAdmin(args []string, in io.Reader) error {
	if len(args) == 0 {
		fmt.Println("Usage: dermaga admin <set-password|totp disable>")
		return nil
	}

	paths := config.ResolvePaths()

	switch args[0] {
	case "set-password":
		if len(args) > 1 {
			return fmt.Errorf("set-password takes no arguments; input password via prompt or stdin")
		}

		password, err := readPassword(in)
		if err != nil {
			return err
		}

		if len(password) < server.MinAdminPasswordLength {
			return fmt.Errorf("password must be at least %d characters long", server.MinAdminPasswordLength)
		}

		// Try communicating over daemon socket first (SRV-2)
		resp, err := callDaemon(paths.DaemonSock, server.RecoveryRequest{
			Action:   "set-password",
			Password: password,
		})
		if err == nil && resp.Success {
			fmt.Printf("Success: %s\n", resp.Message)
			return nil
		}

		// Fallback to direct SQLite access (SRV-2)
		fmt.Println("Daemon inactive or unreachable over socket; accessing SQLite database directly...")
		st, err := store.Open(paths.DBPath)
		if err != nil {
			return fmt.Errorf("opening database directly: %w", err)
		}
		defer st.Close()

		if err := auth.SetAdminPassword(context.Background(), st, "server_command", password); err != nil {
			return fmt.Errorf("setting password: %w", err)
		}
		fmt.Println("Success: Admin password updated and all sessions revoked.")
		return nil

	case "totp":
		if len(args) > 1 && args[1] == "disable" {
			// Try communicating over daemon socket first (SRV-2)
			resp, err := callDaemon(paths.DaemonSock, server.RecoveryRequest{
				Action: "totp-disable",
			})
			if err == nil && resp.Success {
				fmt.Printf("Success: %s\n", resp.Message)
				return nil
			}

			// Fallback to direct SQLite access
			fmt.Println("Daemon inactive or unreachable over socket; accessing SQLite database directly...")
			st, err := store.Open(paths.DBPath)
			if err != nil {
				return fmt.Errorf("opening database directly: %w", err)
			}
			defer st.Close()

			if err := auth.DisableAdminTOTP(context.Background(), st, "server_command"); err != nil {
				return fmt.Errorf("disabling TOTP: %w", err)
			}
			fmt.Println("Success: TOTP two-factor authentication disabled.")
			return nil
		}
		return fmt.Errorf("unknown admin totp command: %v", args)

	default:
		return fmt.Errorf("unknown admin command: %s", args[0])
	}
}

// accessTarget reads the server address, SSH port and login key that the installer stored (INST-6).
func accessTarget(ctx context.Context, st *store.Store) (access.Target, error) {
	var t access.Target
	var err error
	if t.Address, err = st.GetSetting(ctx, access.SettingAddress); err != nil {
		return t, fmt.Errorf("the server address is not recorded yet; run the installer again: %w", err)
	}
	port, err := st.GetSetting(ctx, access.SettingPort)
	if err != nil {
		return t, fmt.Errorf("the SSH port is not recorded yet; run the installer again: %w", err)
	}
	if t.Port, err = strconv.Atoi(port); err != nil {
		return t, fmt.Errorf("stored SSH port %q is not a number", port)
	}
	t.KeyFingerprint, _ = st.GetSetting(ctx, access.SettingKeyFingerprint) // optional
	t.PanelDomain, _ = st.GetSetting(ctx, access.SettingPanelDomain)       // INST-13; empty before an upgrade sets it
	if t.ServerHostname, err = shortHostname(); err != nil {
		return t, err
	}
	return t, t.Validate()
}

// shortHostname is the lowercase first label of the hostname, used in the dermaga-<hostname> alias.
func shortHostname() (string, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("reading the hostname: %w", err)
	}
	return strings.ToLower(strings.SplitN(hostname, ".", 2)[0]), nil
}

// runInstallSettings is called by the installer (as user server) to record what it asked (INST-6).
func runInstallSettings(args []string) error {
	paths := config.ResolvePaths()
	fs := flag.NewFlagSet("install-settings", flag.ContinueOnError)
	address := fs.String("ssh-address", "", "public IP or DNS name of the server")
	port := fs.Int("ssh-port", 0, "SSH port")
	fingerprint := fs.String("login-key-fingerprint", "", "SHA256 fingerprint of the login key")
	panelDomain := fs.String("panel-domain", "", "the panel's domain")
	acmeEmail := fs.String("acme-email", "", "optional e-mail for Let's Encrypt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	*panelDomain = strings.ToLower(strings.TrimSpace(*panelDomain))
	if *panelDomain != "" {
		if err := traefik.ValidateHookDomain(*panelDomain); err != nil {
			return fmt.Errorf("panel domain: %w", err)
		}
	}
	if *acmeEmail != "" && !emailRegex.MatchString(*acmeEmail) {
		return fmt.Errorf("%q is not an e-mail address", *acmeEmail)
	}
	hostname, err := shortHostname()
	if err != nil {
		return err
	}
	t := access.Target{Address: *address, Port: *port, ServerHostname: hostname, KeyFingerprint: *fingerprint}
	if err := t.Validate(); err != nil {
		return err
	}
	st, err := store.Open(paths.DBPath)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer st.Close()
	ctx := context.Background()
	settings := map[string]string{
		access.SettingAddress:        *address,
		access.SettingPort:           strconv.Itoa(*port),
		access.SettingKeyFingerprint: *fingerprint,
	}
	if *panelDomain != "" {
		if owner, _ := st.DomainOwner(ctx, *panelDomain); owner != "" {
			app, _ := st.GetApp(ctx, owner)
			appName := owner
			if app != nil {
				appName = app.DisplayName
			}
			return fmt.Errorf("%s serves the app %s; choose another panel domain or remove it from that app first", *panelDomain, appName)
		}
		settings[access.SettingPanelDomain] = *panelDomain
	}
	if *acmeEmail != "" {
		settings[access.SettingACMEEmail] = *acmeEmail
	}
	for key, value := range settings {
		if err := st.SetSetting(ctx, key, value); err != nil {
			return fmt.Errorf("saving %s: %w", key, err)
		}
	}
	return nil
}

// runPanel prints the laptop command (LAP-1) and the panel URL (INST-12, SRV-1).
func runPanel(args []string) error {
	paths := config.ResolvePaths()

	// dermaga panel requires the daemon (SRV-2)
	resp, err := callDaemon(paths.DaemonSock, server.RecoveryRequest{Action: "status"})
	if err != nil || !resp.Success {
		fmt.Printf("The dermaga daemon is not reachable at %s.\n", paths.DaemonSock)
		fmt.Println("Check daemon status or start it with:")
		fmt.Println("  systemctl --user status dermaga")
		fmt.Println("  systemctl --user start dermaga")
		return fmt.Errorf("dermaga daemon is not reachable at %s", paths.DaemonSock)
	}

	st, err := store.Open(paths.DBPath)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer st.Close()
	t, err := accessTarget(context.Background(), st)
	if err != nil {
		return err
	}
	cmd, err := access.LaptopCommand(t)
	if err != nil {
		return err
	}

	fmt.Println("On your laptop, paste this command once (bash, zsh or fish):")
	fmt.Println()
	fmt.Println(cmd)
	fmt.Println()
	fmt.Printf("It adds a \"Host dermaga\" entry for server@%s port %d to ~/.ssh/config.\n", t.Address, t.Port)

	if t.PanelDomain != "" {
		fmt.Printf("The panel: https://%s\n", t.PanelDomain)
		fmt.Printf("If it is ever unreachable: ssh dermaga, then open %s\n", access.PanelURL)
	} else {
		fmt.Printf("From then on: ssh dermaga, then open %s in your browser.\n", access.PanelURL)
	}

	fmt.Println()
	fmt.Println("Lost this? Run `dermaga panel` on the server.")
	return nil
}

func callDaemon(sockPath string, req server.RecoveryRequest) (*server.RecoveryResponse, error) {
	conn, err := net.DialTimeout("unix", sockPath, 1*time.Second)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return nil, err
	}

	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil, err
	}

	var resp server.RecoveryResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return nil, err
	}

	return &resp, nil
}

// runHookRelay implements the internal hook relay proxy (ported from Spike 3.1).
// It parses nothing and forwards raw bytes without a limit: Traefik reuses connections, so a limit
// per connection would cut uploads off; every daemon route bounds its own body (SEC-15).
func runHookRelay(args []string) error {
	fs := flag.NewFlagSet("hook-relay", flag.ExitOnError)
	listenAddr := fs.String("listen", ":8080", "TCP address to listen on")
	sockPath := fs.String("socket", "/run/dermaga/hooks.sock", "Unix socket destination")
	_ = fs.Parse(args)

	l, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", *listenAddr, err)
	}
	defer l.Close()

	fmt.Printf("Hook relay proxy forwarding %s -> %s\n", *listenAddr, *sockPath)
	return serveRelay(l, *sockPath)
}

// serveRelay copies bytes between each accepted connection and the Unix socket until either side ends.
func serveRelay(l net.Listener, sockPath string) error {
	for {
		clientConn, err := l.Accept()
		if err != nil {
			return err
		}

		go func(c net.Conn) {
			defer c.Close()
			unixConn, err := net.Dial("unix", sockPath)
			if err != nil {
				return
			}
			defer unixConn.Close()

			done := make(chan struct{}, 2)
			go func() {
				_, _ = io.Copy(unixConn, c)
				done <- struct{}{}
			}()
			go func() {
				_, _ = io.Copy(c, unixConn)
				done <- struct{}{}
			}()
			<-done
		}(clientConn)
	}
}

// runProbe implements the rootless container network namespace probe (ported from Spike 3.2).
func runProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	dnsServer := fs.String("dns", "10.89.0.1:53", "DNS server to resolve container names (aardvark-dns)")
	timeout := fs.Duration("timeout", 5*time.Second, "probe timeout")
	hostHeader := fs.String("host", "", "Host header to send (default: the URL's host)")
	verifyToken := fs.String("verify-token", "", "switch verification: send this token and require it back from Traefik's verify router")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: dermaga probe [-dns ip:53] [-host name] [-verify-token t] <url>")
	}
	targetURL := fs.Arg(0)

	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: 2 * time.Second}
			return d.DialContext(ctx, "udp", *dnsServer)
		},
	}

	dialer := &net.Dialer{
		Resolver:  resolver,
		Timeout:   *timeout,
		KeepAlive: -1,
	}

	transport := &http.Transport{
		DialContext: dialer.DialContext,
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   *timeout,
	}

	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Host = *hostHeader
	if *verifyToken != "" {
		req.Header.Set(traefik.VerifyHeader, *verifyToken)
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	duration := time.Since(start)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	fmt.Printf("HTTP %d (%s) in %v\n", resp.StatusCode, resp.Status, duration)
	fmt.Printf("Body: %s\n", string(body))
	if *verifyToken != "" {
		return deploy.CheckVerifyResponse(resp, *verifyToken)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("health probe returned non-2xx status: %d", resp.StatusCode)
}

// runDoctor prints the health checks and fails when one of them fails (INST-11).
func runDoctor() error {
	u, err := user.Current()
	if err != nil {
		return fmt.Errorf("reading the current user: %w", err)
	}
	paths := config.ResolvePaths()
	var st *store.Store
	if _, statErr := os.Stat(paths.DBPath); statErr == nil {
		if opened, openErr := store.Open(paths.DBPath); openErr == nil {
			st = opened
			defer st.Close()
		}
	}
	var mkey []byte
	if k, kErr := os.ReadFile(paths.KeyPath); kErr == nil && len(k) == 32 {
		mkey = k
	}
	results := doctor.Checker{Host: host.NewRealHost(), Store: st, MasterKey: mkey, User: u.Username, Home: u.HomeDir}.Run(context.Background())
	fmt.Print(doctor.Print(results))
	if doctor.Failed(results) {
		return errors.New("some checks failed; see the hints above")
	}
	return nil
}

func runReconcile(args []string) error {
	paths := config.ResolvePaths()

	fs := flag.NewFlagSet("reconcile", flag.ExitOnError)
	dbPath := fs.String("db", paths.DBPath, "Path to SQLite database")
	keyPath := fs.String("key", paths.KeyPath, "Path to master encryption key")
	quadletDir := fs.String("quadlet-dir", paths.QuadletDir, "Path to Quadlet units directory")
	traefikDir := fs.String("traefik-dir", paths.TraefikDynamicDir, "Path to Traefik dynamic configuration directory")
	envDir := fs.String("env-dir", paths.EnvDir, "Path to release env files")
	userUnitDir := fs.String("user-unit-dir", paths.UserUnitDir, "Path to systemd user units (Traefik sockets); empty skips the Traefik step")
	traefikConfigDir := fs.String("traefik-config-dir", paths.TraefikDir, "Path to Traefik static config and acme.json; empty skips the Traefik step")
	prune := fs.Bool("prune", false, "Allow pruning of orphan units even if database contains 0 active apps")
	_ = fs.Parse(args)

	st, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer st.Close()

	// Only databases need the key; a missing one is reported for each of them, and none is created here.
	masterKey, err := crypto.EnsureMasterKey(*keyPath, true)
	if err != nil {
		masterKey = nil
	}
	rec := reconciler.New(host.NewRealHost(), st, reconciler.Config{
		QuadletDir:        *quadletDir,
		TraefikDynamicDir: *traefikDir,
		EnvDir:            *envDir,
		AllowEmptyDBPrune: *prune,
		MasterKey:         masterKey,
		UserUnitDir:       *userUnitDir,
		TraefikDir:        *traefikConfigDir,
		// from a shell the daemon's test drop-in is missing; without it traefik.yml would go back to Let's Encrypt
		ACMECAServer: cmp.Or(os.Getenv(traefik.ACMECAEnv), doctor.DaemonEnv(context.Background(), host.NewRealHost(), traefik.ACMECAEnv)),
	})

	report, err := rec.Reconcile(context.Background())
	if err != nil {
		return fmt.Errorf("reconciliation failed: %w", err)
	}

	fmt.Println("=== Reconciliation Report ===")
	fmt.Printf("Orphans removed:        %d %v\n", len(report.OrphansRemoved), report.OrphansRemoved)
	fmt.Printf("Files re-rendered:      %d %v\n", len(report.FilesReRendered), report.FilesReRendered)
	fmt.Printf("Units started:          %d %v\n", len(report.UnitsStarted), report.UnitsStarted)
	fmt.Printf("Verify routers cleaned: %d %v\n", len(report.VerifyRoutersCleaned), report.VerifyRoutersCleaned)
	fmt.Printf("Switches recovered:     %d %v\n", len(report.SwitchesRecovered), report.SwitchesRecovered)
	fmt.Printf("Draining:               %d %v\n", len(report.Draining), report.Draining)
	fmt.Printf("Foreign files reported: %d %v\n", len(report.ForeignFilesReported), report.ForeignFilesReported)
	for _, e := range report.DatabaseErrors {
		fmt.Printf("Database error:         %s\n", e)
	}
	if report.SafeDefaultTriggered {
		fmt.Println("Safe default active:    preserved managed units/configs because database has 0 active apps")
	}
	for _, m := range report.LiveImagesMissing { // only the daemon starts them, under the app's lock
		fmt.Printf("Image missing:          %s needs %s; the daemon pulls it and starts the unit when it starts (systemctl --user restart dermaga.service)\n", m.Service, m.ImageRef)
	}
	if _, err := callDaemon(paths.DaemonSock, server.RecoveryRequest{Action: "wake-traefik-pull"}); err == nil {
		if report.TraefikRestartPending {
			fmt.Println("Traefik:                triggered immediate image pull retry on running daemon")
		}
	} else if report.TraefikRestartPending {
		fmt.Println("Traefik:                downloading its new image, then restarting it")
		if err := rec.PullAndRestartTraefik(context.Background()); err != nil {
			return err
		}
	}
	rec.WaitDrains()
	return nil
}

func newUpdateManager(st *store.Store, h host.Host, eng *deploy.Engine, bin, dbPath string) (*update.Manager, error) {
	releasesURL := update.DefaultReleasesURL
	if v := os.Getenv(update.ReleasesURLEnv); v != "" {
		if err := update.ValidateReleasesURL(v); err != nil {
			return nil, fmt.Errorf("%s: %w", update.ReleasesURLEnv, err)
		}
		releasesURL = v
		fmt.Printf("Warning: update checks use the test release source %s (%s)\n", v, update.ReleasesURLEnv)
	}
	return &update.Manager{
		Source:     update.Source{ReleasesURL: releasesURL},
		Host:       h,
		Store:      st,
		Current:    Version,
		Arch:       runtime.GOARCH,
		Bin:        bin,
		ResultPath: filepath.Join(filepath.Dir(dbPath), "update-result.json"),
		Busy:       eng.Busy,
		DiskFull: func(ctx context.Context) bool {
			pct, ok := eng.DiskUsedPercent(ctx)
			return ok && pct >= 95
		},
	}, nil
}

// runUpdate runs the update job (apply) or the recovery command (rollback). Both run outside
// dermaga.service: from the panel in a transient unit, from the installer, or from a shell.
func runUpdate(args []string) error {
	if err := server.EnsureNonRoot(); err != nil {
		return err
	}
	if len(args) == 0 {
		return errors.New("usage: dermaga update rollback | dermaga update apply --binary FILE --sha256 HEX --from VERSION --to VERSION")
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		bin = resolved
	}
	paths := config.ResolvePaths()
	job := &update.Job{
		Host:       host.NewRealHost(),
		Bin:        bin,
		DBPath:     paths.DBPath,
		ResultPath: filepath.Join(filepath.Dir(paths.DBPath), "update-result.json"),
		Out:        os.Stdout,
		Health:     update.PanelHealth(&http.Client{Timeout: 2 * time.Second}, "http://127.0.0.1:7070"),
	}
	ctx := context.Background()

	var res update.Result
	switch args[0] {
	case "apply":
		fs := flag.NewFlagSet("update apply", flag.ExitOnError)
		staged := fs.String("binary", "", "verified binary to install")
		digest := fs.String("sha256", "", "its SHA-256 from the release's checksums.txt")
		from := fs.String("from", Version, "version being replaced")
		to := fs.String("to", "", "version being installed")
		_ = fs.Parse(args[1:])
		if *staged == "" || *digest == "" || *to == "" {
			return errors.New("update apply needs --binary, --sha256 and --to")
		}
		res = job.Apply(ctx, *staged, *digest, *from, *to)
		if res.Outcome != update.OutcomeUpdated {
			os.Exit(1)
		}
	case "rollback":
		job.BackToWeb = func(ctx context.Context) error {
			st, err := store.Open(paths.DBPath)
			if err != nil {
				return err
			}
			defer st.Close()
			return deploy.NewEngine(st, job.Host, nil, nil, deploy.Config{QuadletDir: paths.QuadletDir}).BackToWeb(ctx)
		}
		fmt.Printf("dermaga %s: going back to the previous version kept at %s.previous\n", Version, bin)
		res = job.Rollback(ctx, Version)
		if res.Outcome != update.OutcomeRolledBack {
			os.Exit(1)
		}
	default:
		return fmt.Errorf("unknown update command %q (apply, rollback)", args[0])
	}
	return nil
}

// reconcileSummary is what the daemon logs after its startup reconciliation; foreign files get their
// own line, since they explain why dermaga does not run Traefik or a unit (DEC-17).
func reconcileSummary(r *reconciler.Report) []string {
	var lines []string
	if len(r.OrphansRemoved) > 0 || len(r.FilesReRendered) > 0 || len(r.UnitsStarted) > 0 || len(r.VerifyRoutersCleaned) > 0 || len(r.SwitchesRecovered) > 0 || len(r.Draining) > 0 {
		lines = append(lines, fmt.Sprintf("Startup reconciliation complete: %d orphan(s) removed %v, %d file(s) re-rendered, %d unit(s) started, %d verify router(s) cleaned, switches recovered: %v, draining: %v",
			len(r.OrphansRemoved), r.OrphansRemoved, len(r.FilesReRendered), len(r.UnitsStarted), len(r.VerifyRoutersCleaned), r.SwitchesRecovered, r.Draining))
	}
	if len(r.RoutesRefused) > 0 {
		lines = append(lines, "App routes on the panel domain taken out of Traefik: "+strings.Join(r.RoutesRefused, ", ")+"; remove the panel domain from those apps in the panel")
	}
	if len(r.DatabaseErrors) > 0 {
		lines = append(lines, "Databases that could not be restored or started: "+strings.Join(r.DatabaseErrors, "; "))
	}
	if len(r.ForeignFilesReported) > 0 {
		lines = append(lines, "Foreign files left alone (no dermaga marker): "+strings.Join(r.ForeignFilesReported, ", ")+"; see `dermaga doctor`")
	}
	return lines
}

// runMigrate is the help for moving a server set up with vps-setup.sh (MIG-1).
func runMigrate(args []string) error {
	if err := server.EnsureNonRoot(); err != nil {
		return err
	}
	if len(args) != 1 || args[0] != "bridge" {
		return errors.New("usage: dermaga migrate bridge")
	}
	return migrate.Run(context.Background(), host.NewRealHost(), config.ResolvePaths().TraefikDynamicDir, os.Stdout)
}

var emailRegex = regexp.MustCompile(`^[^@\s"'\x60$;]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)

// runInstallState tells the installer, without migrating or writing the database, whether an admin
// password exists and which panel domain is stored, so a re-run asks for neither (INST-13, INST-14).
func runInstallState(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("install-state", flag.ContinueOnError)
	domain := fs.String("domain", "", "also say which app serves this domain (domain_owner=NAME)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	vals, err := store.ReadSettings(config.ResolvePaths().DBPath, auth.SettingAdminPassword, access.SettingPanelDomain)
	if err != nil {
		return err
	}
	if vals[auth.SettingAdminPassword] != "" {
		fmt.Fprintln(out, "admin_password=yes")
	} else {
		fmt.Fprintln(out, "admin_password=no")
	}
	if d := vals[access.SettingPanelDomain]; d != "" {
		fmt.Fprintf(out, "panel_domain=%s\n", d)
	}
	if *domain != "" {
		owner, err := store.ReadDomainOwner(config.ResolvePaths().DBPath, strings.TrimSuffix(strings.TrimSpace(*domain), "."))
		if err != nil {
			return err
		}
		if owner != "" {
			fmt.Fprintf(out, "domain_owner=%s\n", owner)
		}
	}
	return nil
}

// checkDomain is the installer's DNS check of the panel domain (INST-13); lookup nil = the system
// resolver, or --resolver (test-only, DEC-44).
func checkDomain(out io.Writer, args []string, lookup access.DNSLookup) error {
	fs := flag.NewFlagSet("check-domain", flag.ContinueOnError)
	domain := fs.String("domain", "", "the domain to check")
	resolver := fs.String("resolver", "", "test only: ask this DNS server (host:port)")
	var addrs []string
	fs.Func("address", "an address of this server (repeat for IPv4 and IPv6)", func(v string) error {
		addrs = append(addrs, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	d := strings.ToLower(strings.TrimSpace(*domain))
	if err := traefik.ValidateHookDomain(d); err != nil {
		return fmt.Errorf("panel domain: %w", err)
	}
	if lookup == nil {
		lookup = access.LookupFor(*resolver)
	}
	if ok, msg := access.CheckPanelDomain(context.Background(), d, addrs, lookup); !ok {
		fmt.Fprintln(out, msg)
		return fmt.Errorf("the DNS of %s does not point to this server yet", d)
	}
	fmt.Fprintf(out, "DNS of %s points to this server\n", d)
	return nil
}
