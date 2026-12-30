# Architecture

**§1 is set by the project owner.** Do not change it without asking; if you believe a decision must
change, say so in your report and why. Decisions marked **(verify in M0)** rest on host behavior that
M0 confirms on `dermaga-vm` before code depends on it. **§2 onward is written and kept current by the
implementer** (first in M0, then whenever packages, routes, schema, state machines, generated files or
decisions change).

---

## 1. Fixed decisions

### 1.1 Technology

| Area               | Decision |
| ------------------ | -------- |
| Language and build | **Go**, standard library first (`net/http` routing, `database/sql`, `flag`, `log/slog`, `crypto/*`, `embed`, `os/exec`). **One static binary** (`CGO_ENABLED=0`) for amd64 and arm64 that is the daemon, the three server commands (`SRV-1`), and the small helpers that run elsewhere (`hook-relay` inside the hook relay container, `probe` inside the rootless network namespace). Linters and code generators as `tool` directives in `go.mod`. `make check` runs everything. |
| Web UI             | **SvelteKit** with `adapter-static` (SPA), **Svelte 5 runes**, **Tailwind CSS v4**, TypeScript strict, built with **Bun** (`bun.lock` committed), embedded in the binary. No Node or Bun at runtime. API types generated from Go structs (tygo). The panel is the only user interface. |
| Host               | **Debian 13 only.** One Linux user `server` owns everything. dermaga runs as a **systemd user service** with lingering; it refuses to run as root. |
| Containers         | **Rootless Podman with Quadlet** under the systemd user manager. No Docker, no Compose, no Podman API socket in any container. Every generated unit set is validated with Quadlet's dry run before it is installed. Units declare `[Quadlet] DefaultDependencies=false` to eliminate the 90 s `podman-user-wait-network-online.service` boot delay. Resource limits mapped via `PodmanArgs=--memory=... --cpus=...`. Stateless apps have no volumes and deploy blue-green; stateful apps may attach dermaga-managed named Podman volumes (no host bind mounts) and deploy with the recreate strategy. Managed databases (PostgreSQL first) are containers of the same kind: network `web` only, one dermaga-managed volume each, recreated in place, never routed by Traefik. Every app and database also gets a network alias equal to its service name on `web` (`NET-1`); container names keep the release number. Known limit: during a blue-green switch both releases answer to the app's alias until the old one stops. Internal-only apps have no route and deploy with recreate (`NET-2`). |
| Uploads            | Files reach volumes and databases only through the panel's resumable upload (`VOL-9`, `DB-10`): parts staged under dermaga's data folder (0700), archives extracted with `os.Root` inside `podman unshare` by dermaga's own binary, never through host bind mounts or the host's `tar`. |
| Scheduled jobs     | systemd user timers (`dg-job-<id>.timer`) start `dermaga job run <id>`, which asks the daemon over `daemon.sock`; the daemon runs `podman exec` in the app's live container and records the run (`JOB-1`–`JOB-7`). |
| Reverse proxy      | **Traefik v3** in a container, socket-activated on :80/:443 (TCP 80 via `traefik-http.socket`, and TCP + UDP 443 via `traefik-https.socket` with shared `FileDescriptorName=websecure` for HTTP/3, verified in M0 on production and `dermaga-vm` per HOST-6) by user-manager sockets, **file provider only**. dermaga writes every dynamic file from typed structs (as JSON, which Traefik accepts in `.yml`). Default middleware reproduces `vps-setup.sh`'s headers, rate limit and compression; middleware chains are per router. |
| HTTPS              | **Traefik's ACME** with Let's Encrypt issues and renews certificates; dermaga only configures the resolver and reads the result to show certificate status (`TLS-3`). Certificate storage at `~/.local/share/dermaga/traefik/acme.json` owned by `server`, 0600. Development uses Pebble (local ACME test server) on `dermaga-vm` behind NAT; staging/production on real hosts. (verified in M0: HTTP-01 and TLS-ALPN-01 both work with socket activation, see EVIDENCE.md §7). |
| Panel access       | Public on the panel domain through Traefik (HTTPS, Let's Encrypt) via a relay container to a daemon Unix socket (`$XDG_RUNTIME_DIR/dermaga/panel.sock`); also `127.0.0.1:7070` for recovery through SSH local forwarding. The public socket serves nothing until an admin password exists. |
| Server commands    | The three commands of `SRV-1` talk to the daemon over a **Unix socket (0600)**; its file mode is the authentication. If the daemon is inactive, recovery commands (`dermaga admin set-password` and `dermaga admin totp disable`) fall back to direct SQLite access via the shared store package (WAL + `busy_timeout`), revoking all active sessions. |
| State              | **SQLite** (`modernc.org/sqlite`, no cgo), one database file at `~/.local/share/dermaga/dermaga.db` (0600), numbered SQL migrations. Migrations are append-only (from 2026-12-13, whatever the version). Settings live in SQLite; there is no config file to edit. |
| Secrets            | Encrypted at rest with **AES-256-GCM** under a master key file at `~/.config/dermaga/master.key` (0600), bound to their column; database credentials too. Env files for Podman are plaintext 0600 (stated honestly in the docs). A database container gets its password as a file from a Podman secret, never as an environment variable; Podman's secret store is plaintext 0600 as well. |
| GitHub             | **GitHub App only.** Created by the manifest flow from the panel with redirects to `https://<panel domain>` in the browser; webhook URL and freshly generated 32-byte secret configured post-conversion via `PATCH /app/hook/config` (App JWT); per-fetch installation tokens scoped to one repo, passed to git through environment config only (HTTP Basic auth `x-access-token`); the App JWT on `crypto/rsa`; a handful of REST endpoints on `net/http`. |
| Webhooks           | One server-wide endpoint, served on the panel's **Unix socket** (`$XDG_RUNTIME_DIR/dermaga/panel.sock`) and reached by Traefik through a tiny relay container on network `web` that forwards bytes and parses nothing. Reached via canonical path `/hooks/github-app` on the panel domain. No new host TCP port. All validation in the daemon: HMAC `X-Hub-Signature-256` constant-time compare, reject non-POST, bounded read (`http.MaxBytesReader`) with 25 MiB body cap, unknown events 2xx ignored (verified in M0 per SEC-3 and SEC-11; see EVIDENCE.md §4 and Step 2 §5). |
| Deploys            | One global build queue. Bare mirrors and `git archive` exports in cache; `podman build` with limits; build-time variables passed as `--build-arg`, with clear notice that values can be embedded in image history (secrets must not be set as build variables; `--secret` mount deferred to v1.1, verified in M0). **Blue-green for stateless apps; recreate (pull/build first, then stop old → start new) for apps with named volumes.** Health checks run from the rootless network namespace (5 s stability window if health check is "none", verified in M0; see EVIDENCE.md §5). Every route change is **verified through Traefik** (a temporary per-switch token router on an internal entry point) and restored on failure. Images and runtime configuration snapshots of the last 5 releases kept for rollback. |
| Installer          | **Bash**, interactive, from a GitHub release asset; checksum-verified binary download. Asks for the panel domain and checks its DNS before any change; sets one password for sudo and the panel. Ensures host systemd wires `multi-user.target` to `network-online.target` so system-level network readiness succeeds in < 2 s. |
| Updates            | In the panel on request: checksum-verified download, atomic replace, automatic restore of the previous version if the new one fails to start. |
| Language           | UI, server command output, code, comments, docs and commit messages English. |
| Delivery           | GitHub releases: static binaries for both architectures, `checksums.txt`, `install.sh`. |

### 1.2 Security requirements (all mandatory)

Exposure

- **SEC-1** Nothing runs as root after installation.
- **SEC-2** The panel is reachable publicly only through Traefik on the panel domain over HTTPS, and
  only after the installer has set the admin password; its loopback listener binds `127.0.0.1` only.
- **SEC-3** DNS-rebinding protection: requests on the loopback listener whose `Host` is not
  `127.0.0.1:<port>` or `localhost:<port>`, and on the public socket whose `Host` is not the panel
  domain, are rejected; mutating requests need a matching `Origin`. Mutating requests carry JSON, except the
  database dump route and the upload part routes, with the same `Origin` check. The client address for limits and
  bans comes from Traefik's header only on the public socket; Traefik's public entry points trust no
  client-supplied `X-Forwarded-For` or `X-Real-Ip` (no `trustedIPs`).
- **SEC-4** The only public entry points are Traefik on 80/443: app routes and the panel domain (the
  panel and `/hooks/github-app`). No new host TCP port; no published container ports.
- **SEC-5** No container, including Traefik, gets the Podman API socket.
- **SEC-6** Network access never replaces the panel login.

Authentication and secrets

- **SEC-7** argon2id password, optional TOTP, login backoff and a fail2ban jail (`HOST-8`). Session
  cookie `HttpOnly; SameSite=Strict; Path=/`, on the panel domain also `Secure` with the `__Host-`
  prefix; only its hash stored; idle and absolute limits enforced on the server.
- **SEC-8** The admin password is set only by the installer or by `dermaga admin set-password` (at
  least 12 characters); there is no setup token and no setup mode.
- **SEC-9** Every secret (env values, database credentials, the GitHub App key and webhook secret) encrypted at rest; never
  logged; never shown after creation; one value at a time can be copied, which is audited; masked in build
  logs (values under 4 characters excepted, DEC-36).
- **SEC-10** Password and TOTP changes on the panel require re-authentication.

Webhooks

- **SEC-11** Verify `X-Hub-Signature-256` (HMAC-SHA256, constant-time compare) **before** parsing JSON;
  bounded read (`http.MaxBytesReader`) with body limit 25 MiB. On verification failure, log only the
  delivery ID, event, source and "signature mismatch" — never log the expected signature, received
  signature, secret or payload (avoids turning logs into a signature oracle).
- **SEC-12** Accept only `push` and the installation events; deploy only for a repo and branch that
  belong to an app.
- **SEC-13** Dedupe on `X-GitHub-Delivery`; respond `202` immediately and enqueue; rate-limit per app
  after the signature is valid.
- **SEC-14** Responses don't reveal whether a repo is known: an unknown repo gets the same `202` as a
  known one.
- **SEC-15** Every listener has read-header, read, write and idle timeouts, and every route a request body limit (a
  small default for all routes; only the upload and restore routes raise it, after authentication). The relay forwards
  bytes without parsing and without a byte limit of its own.

Host commands and generated files

- **SEC-16** No shell interpolation anywhere: commands run as argument lists with timeouts, also inside
  containers.
- **SEC-17** Every name that reaches a command or a path is validated
  (`^[a-z][a-z0-9-]{0,30}[a-z0-9]$` plus reserved names). This covers app, volume and database names;
  resources derived from them carry the prefixes `app-`, `vol-` and `db-`.
- **SEC-18** Generated files come from typed serialization, written atomically; dermaga never touches a
  unit or file without its own prefixes.

Containers

- **SEC-19** `NoNewPrivileges`, all capabilities dropped by default (per-app additions), memory, CPU and
  pids limits by default, no privileged mode, no host bind mounts (only dermaga-managed named Podman volumes).

Supply chain

- **SEC-20** Minimal dependencies, each justified in `docs/DEPENDENCIES.md`; lockfiles committed; exact
  versions everywhere, including CI actions (by SHA) and images (tag and digest).
- **SEC-21** `govulncheck` in CI; advisories re-checked at every milestone.
- **SEC-22** The installer and the panel's update refuse a binary whose checksum cannot be verified.
- **SEC-23** No telemetry, no phone-home.

Accepted residual risks (each goes into `docs/THREAT-MODEL.md`): the parts of one project reach each other, so an app
can reach a database of its project that it is not linked to (the password still protects it); public apps of different
projects can reach each other over network `web`, by address and by container name; `net.ipv4.ip_unprivileged_port_start = 80` for the user-manager
sockets; plaintext env files and Podman secrets (0600); a sudo-capable `server` user; a public admin panel (password +
optional TOTP, rate limits, fail2ban); a fail2ban ban blocks the address from every app on the server; a job or a start
command runs with the app's rights inside its container; an app that trusts `X-Forwarded-For` from the `web` subnet
trusts every container on it.

---

---

## 2. Overview

Dermaga is designed as an autonomous, single-binary server platform running entirely within the unprivileged user session of Linux user `server` on **Debian 13**. It isolates application containers, reverse proxying, and administration through strict boundary layers:

```mermaid
flowchart TD
    subgraph External["External Network & Operators"]
        Operator["Operator Laptop"] -- "SSH Port 4222 (Local Forwarding)" --> SSHD["sshd (127.0.0.1:7070)"]
        PublicUser["Public Web Users"] -- "TCP 80, 443 / UDP 443 (HTTP/3)" --> Sockets["Systemd Sockets (traefik-http, traefik-https)"]
        GitHub["GitHub Webhooks"] -- "POST /hooks/github-app" --> Sockets
    end

    subgraph HostSystem["Host User Session (user: server)"]
        SSHD --> Panel["Panel & API (127.0.0.1:7070)"]
        Daemon["Dermaga Daemon (systemd user unit)"]
        Panel --- Daemon
        DB[("SQLite dermaga.db (0600)")] --- Daemon
        MasterKey[("master.key (0600)")] --- Daemon

        subgraph RuntimeDir["$XDG_RUNTIME_DIR/dermaga (0700 tmpfs)"]
            DaemonSock["daemon.sock (0600)"] --- Daemon
            PanelSock["panel.sock (0600, silent until an admin password exists)"] --- Daemon
        end

        subgraph DynamicDir["~/.local/share/dermaga/traefik/dynamic (0700)"]
            TraefikConfig["Dynamic Configs (*.yml holding JSON)"] --- Daemon
            AcmeJSON["acme.json (0600)"] --- Daemon
        end
    end

    subgraph ContainerNet["Rootless Bridge Network: web (10.89.0.0/24)"]
        Sockets -- "Inherited File Descriptors" --> Traefik["Traefik Proxy (rootless, no podman.sock)"]
        TraefikConfig -. "Directory Watch (inotify)" .-> Traefik
        AcmeJSON -. "Certificate Storage" .- Traefik

        Traefik -- "Reverse Proxy (HTTP)" --> AppActive["Active Release (e.g. app-blue)"]
        Traefik -- "Verify Route (Token)" --> AppGreen["New Release (app-green)"]
        Traefik -- "panel domain (and, until it moves, an rc.6 hook domain's /hooks/github-app)" --> HookRelay["hook-relay container"]

        HookRelay -- "TCP:8080 -> UNIX-CONNECT" --> PanelSock
    end

    subgraph HealthChecks["Rootless Network Namespace Isolation"]
        Probe["dermaga probe (pasta netns)"] -- "HTTP probe via Aardvark-DNS" --> AppGreen
    end
```

### Boundary & Exposure Rules
1. **Public Inbound:** Only ports `80` (TCP), `443` (TCP and UDP for HTTP/3), and `4222` (SSH) are listening on host interfaces. Ports 80 and 443 are owned by systemd user sockets (`traefik-http.socket`, `traefik-https.socket`) and inherited by Traefik. No container exposes host ports directly; Traefik's internal verify entrypoint (`:8099`, DEC-33) is bound only inside its container on the `web` network (`HOST-1`, `HOST-6`, verified in [EVIDENCE.md §7](evidence/M0/EVIDENCE.md#7-spike-34-traefik-acme-with-socket-activation--http3-decision)).
2. **Panel Inbound:** The panel is public on its domain (`PNL-1`, DEC-52, DEC-53): Traefik routes `https://<panel domain>` (`01-panel.yml`) over network `web` to the `hook-relay` container, which forwards bytes to `$XDG_RUNTIME_DIR/dermaga/panel.sock`. That socket drops every connection until an admin password exists, serves the panel only for `Host` = the panel domain (404 otherwise), wants `Origin: https://<panel domain>` on mutating requests, sets the `__Host-dermaga_session` cookie (`Secure`, `HttpOnly`, `SameSite=Strict`) and takes the client address from `X-Real-Ip`, which Traefik sets to its TCP peer because its entry points trust no forwarded headers. `127.0.0.1:7070` stays for recovery through the SSH tunnel (`LAP-1`; plain `dermaga_session` cookie, client address = TCP peer). Stream-local forwarding is refused by sshd (`HOST-2`, `LAP-3`, verified in [EVIDENCE.md §11](evidence/M0/EVIDENCE.md#11-spike-38-ssh-port-forwarding--stream-local-enforcement)).
3. **Webhook Intake:** Webhooks arrive over public HTTPS at `/hooks/github-app`, served on `panel.sock` for the panel domain and, on a server set up before M12 until Settings → Panel moves it (`GHA-9`, DEC-54), for its old hook domain. The relay forwards bytes without parsing and, from M17, without a per-connection byte limit; each daemon route bounds its own body (`SEC-15`; the webhook keeps its 25 MiB, `SEC-11`) (`SEC-3`, verified in [EVIDENCE.md §4](evidence/M0/EVIDENCE.md#4-spike-31-hook-relay--host-loopback-isolation)).
4. **Host Isolation:** Application containers reside on rootless bridge networks: one per project (`dg-net-<project>`, `isolate=strict`), and `web` (`10.89.0.0/24`) for Traefik, `hook-relay` and the public apps (`NET-1`, §5.5b). Netavark and Pasta ensure containers cannot route to host loopback `127.0.0.1` (`HOST-3`, verified in [EVIDENCE.md §4](evidence/M0/EVIDENCE.md#4-spike-31-hook-relay--host-loopback-isolation)).
5. **Zero Podman Socket Access:** Neither Traefik nor application containers have access to `podman.sock` (`SEC-5`). Traefik uses the file provider exclusively.
6. **Internal Health Probes:** Container health checks originate inside the rootless network namespace via `aardvark-dns` container name resolution, asked at the gateway of the project's network, eliminating host port publication (`DEP-1`, verified in [EVIDENCE.md §5](evidence/M0/EVIDENCE.md#5-spike-32-http-probe-in-rootless-netns-via-aardvark-dns)).

---

## 3. Components

### Code map

One line per directory that exists in the repository; start here, then read the detail below.

| Path | Purpose |
| --- | --- |
| `cmd/dermaga/` | CLI entry point: daemon, recovery commands (incl. `update rollback`), `panel`, `doctor`, helpers (incl. `update apply`, the update job) (`main.go`); `volume-extract` (run in `podman unshare`) and `job run` (run by a job's timer) (`volume_job.go`) |
| `internal/access/` | Laptop command `LAP-1` (marked `Host dermaga` block) from the stored address, port and key fingerprint; the DNS check (`TLS-2`) and its test-only resolver override (DEC-44) |
| `internal/auth/` | Argon2id passwords, sessions with idle and absolute limits, login rate limiting, TOTP |
| `internal/builder/` | Bare Git mirror caching, `git archive` export, `podman build` with limits (`DEP-7`), chunk-safe `SEC-9` masking, bounded `LogHub` (`DEP-8`, `LOG-2`) |
| `internal/config/` | XDG paths, default port and socket paths (`paths.go`) |
| `internal/crypto/` | AES-256-GCM at rest bound to column names, master key, HMAC verification |
| `internal/deploy/` | Single global build queue (`DEP-5`), releases started next to the live one with a verified Traefik switch, drain and retention (`DEP-1`, `DEP-2`, `DEP-4`), rollback, memory check, health probing (`APP-5`), cancel/failure cleanup (`DEP-6`), app removal (`APP-9`); one route builder for switch, reconciler and panel edits, route changes proven through Traefik before they are saved (`APP-10`), the domain watcher: DNS gate, failed certificate orders, outdated routes (`route.go`, DEC-38–DEC-41); server defaults in `00-global.yml`, proven like a route (`defaults.go`, DEC-42, DEC-45); managed databases: lifecycle, image refresh, app links, dumps (`database.go`, `DB-1`–`DB-9`); variable references resolved into a release's environment (`ResolveReference` in `database.go`, `APP-13`); internal-only apps always recreate and never get a route (`NET-2`); resumable uploads and their unpacking (`upload.go`, `VOL-9`), Download volume (`volume_download.go`, `VOL-10`), Restore dump with the kept pre-restore dump (`restore.go`, `DB-10`), scheduled jobs on systemd user timers (`jobs.go`, `JOB-1`–`JOB-7`) |
| `internal/picture/` | Website pictures: `og:image` with the address rules of the webhook sender, and a small copy (DEC-65) |
| `internal/doctor/` | Host health checks (`DOC-1`) and how to fix each failure, including certificates close to expiry (`TLS-4`), the test-only DNS resolver (DEC-44), the test-only release source (DEC-48) and Traefik files written by another tool (DEC-49) |
| `internal/github/` | GitHub App JWT (`crypto/rsa`), manifest flow, installations, repositories, repo-scoped tokens (`GHA-1`–`GHA-6`, `DEC-09`) |
| `internal/host/` | The host boundary: commands with argument slices and timeouts, atomic writes; `RunInterruptible` ends `podman exec` by tagging it with `DERMAGA_EXEC_TOKEN` and signalling its host process group from `podman unshare` (TERM, then KILL after 10 s), because Podman 5.4.2 (Debian 13) does not forward SIGTERM from the client into the container; faked in tests |
| `internal/migrate/` | Moving from vps-setup.sh (`MIG-1`, DEC-49): `dermaga migrate bridge` turns the running containers' Traefik labels into one file-provider route file |
| `internal/name/` | Project name and every derived prefix (`dg-`, `app-`, `db-`); which names may also be a network alias (`AliasConflict`, `NET-1`, `NET-3`) |
| `internal/quadlet/` | Quadlet unit generator (apps, Traefik, databases in `database.go`), golden files in `testdata/`; the start command split like a shell line and quoted for `Exec=` (`command.go`, `APP-12`) |
| `internal/reconciler/` | Startup reconciliation (`DEP-10`) including recovery of an interrupted switch, Traefik and `hook-relay` install/start, removal of app routes that claim the panel domain (DEC-54); fetches dermaga's Traefik image ahead while another tool's Traefik runs (DEC-49); units, env files and password secrets of databases (`databases.go`, `DB-9`) |
| `internal/server/` | Loopback HTTP server, recovery socket, the public panel socket (`panel.go`: `panel.sock` gate, Host/Origin, `__Host-` cookie, `X-Real-Ip`, fail2ban line, CSP from the embedded build), embedded UI (`dist/` is built by `make ui`); projects (`projects.go`, `PRJ-1`–`PRJ-5`), databases (`databases.go`, `DB-1`–`DB-9`), domains (`domains.go`), headers, middleware and server defaults (`routing.go`, `APP-3`, `APP-4`, `APP-11`), internal only (`network.go`, `NET-2`), variable references (`references.go`, `APP-13`), uploads, Download volume and restores (`uploads.go`), jobs (`jobs.go`); one body limit for every route (`limitBody` in `server.go`, `SEC-15`; only the webhook and upload parts get more, named in `routes_bodylimit_test.go`) |
| `internal/store/` | SQLite persistence and migrations (`projects.go`, `apps.go`, `releases.go`, `references.go`, `uploads.go` with the restore history, `jobs.go`); the database backup taken before a migration, its check and restore (`backup.go`, DEC-47) |
| `internal/update/` | Updating dermaga (`UPD-1`–`UPD-4`, `SEC-22`): the release check only on click, download and SHA-256 check (`release.go`), the update job that swaps the binary, proves the new daemon and restores the previous one (`job.go`), the daemon's update state (`manager.go`), DEC-47, DEC-48 |
| `internal/volextract/` | Unpacks an uploaded `.tar`, `.tar.gz` or single file into a volume through `os.Root`: every entry is checked before anything is written, each file is written under a temporary name and renamed (`VOL-9`) |
| `internal/traefik/` | Traefik static and dynamic file generator (one router per host, DEC-39; server defaults referenced as `default-*@file`, DEC-42), pinned image (`types.go`), `acme.json` reader and Traefik log parser for certificate status (`certs.go`, `TLS-3`, `TLS-4`) |
| `internal/webhook/` | GitHub webhook intake, mounted on `panel.sock` at `/hooks/github-app` (`GHA-7`, `GHA-8`, `SEC-11`–`SEC-14`); a verified push becomes a `webhook.Push` for `deploy.Engine.HandlePush` (`APP-8`) |
| `install/` | `install.sh` (runs as root), its fake-host tests (`install_test.go`), fixtures in `testdata/` |
| `ui/` | SvelteKit panel: `src/routes/` pages, `src/lib/` API client and generated types, `e2e/` Playwright tests, `scripts/` UI tooling |
| `test/vm/` | VM scenarios and demo state (`seed.sh`) for `dermaga-vm` |
| `test/ci/` | Local rehearsal of CI and release workflow jobs (`simulate_release.sh`) |
| `scripts/` | Repository tooling: `evidence-run`, `check-commits`, `check-policy` (part of `make check`) |

Dermaga is organized strictly per `docs/CONVENTIONS.md` into `cmd/dermaga`, `internal/<package>`, and an embedded SvelteKit 3 Single-Page Application:

### Entrypoint & Subcommands (`cmd/dermaga`)
- `cmd/dermaga`: Main CLI entrypoint for the single static binary (`CGO_ENABLED=0`). Runs the long-running daemon (`dermaga daemon`), server recovery commands (`dermaga admin set-password`, `dermaga admin totp disable`), operator status helper (`dermaga panel`), health check diagnostic (`dermaga doctor`), and small rootless helpers executed elsewhere (`dermaga hook-relay` inside the hook relay container, `dermaga probe` inside the rootless network namespace).

### Internal Packages (`internal/`)
- `internal/config`: Paths and directory resolution per XDG base directory specification, default port and socket paths (`$XDG_RUNTIME_DIR/dermaga/daemon.sock`, `~/.local/share/dermaga/dermaga.db`).
- `internal/auth`: Session token generation (CSPRNG, SHA-256 token hashing), Argon2id password hashing and constant-time verification, session expiration and revocation (`SEC-6`, `SEC-7`).
- `internal/host`: Host boundary interface and execution layer (`CONVENTIONS.md` §0.5). Executes all host commands via `exec.CommandContext` with argument slices and timeouts, strictly without shell interpolation (`SEC-16`), and performs atomic file writes (`fsync`, tempfile rename, directory `fsync`). Replaced with a fake host in unit and integration tests.
- `internal/name`: Single source of truth for the project name and all derived resource identifiers and prefixes (`dg-`, `app-`), guaranteeing consistent naming across Quadlet files, systemd services, container names, networks, and Traefik routers (`CONVENTIONS.md` §2). Never hard-coded elsewhere.
- `internal/store`: SQLite persistence layer using pure Go `modernc.org/sqlite` (WAL mode, `busy_timeout`), managing migrations, settings, apps, deployments, sessions, and audit logs. Transactions begin with `BEGIN IMMEDIATE` (`_txlock=immediate`): a deferred one that reads first fails at once with `SQLITE_BUSY` when another connection wrote meanwhile, without waiting for `busy_timeout` (found in CI run 50230644699).
- `internal/crypto`: AES-256-GCM authenticated encryption at rest bound to column names, master key initialization, and constant-time HMAC-SHA256 verification (`SEC-11`).
- `internal/github`: GitHub App authentication (RS256 JWT minting via `crypto/rsa`), manifest flow handling, repo-scoped installation access tokens, and webhook parsing.
- `internal/builder`: Build queue manager (`DEP-5`), bare Git mirror caching (`~/.cache/dermaga/mirrors`), `podman build` runner with resource limits, and streaming SEC-9 secret masking.
- `internal/quadlet`: Quadlet `.container` and `.network` generator enforcing `[Quadlet] DefaultDependencies=false` and resource limits mapping (`PodmanArgs=--memory=... --cpus=...`).
- `internal/traefik`: Traefik dynamic routing configuration generator (JSON-in-`.yml`), atomic file rename publisher, and `acme.json` certificate state reader.
- `internal/reconciler`: Systemd user service supervisor, Quadlet dry-run validator, blue-green deployment orchestrator, and automatic rollback coordinator (`DEP-10`).
- `internal/server`: HTTP server bound strictly to `127.0.0.1:7070` providing the REST API, session management, TOTP 2FA, rate limiting, and serving the embedded UI.
- `internal/access`: the one-line laptop command (`LAP-1`) built from the stored SSH address, port and login key fingerprint; validates every value it puts into the command.
- `internal/picture`: gets the `og:image` of a website and makes a small copy of it (DEC-65).
- `internal/doctor`: host health checks (`DOC-1`) run by `dermaga doctor` and by the installer (`INST-11`): lingering, subuids/subgids, Traefik sockets, Podman version, Traefik running, `network-online.target`, clock, disk. Checks for domains, GitHub, TOTP and certificates join with those features.

### Installer (`install/`)
- `install/install.sh`: the Bash installer (`INST-*`, `HOST-*`, `LOCK-*`), run as root from a release asset. It owns everything that needs root (packages, user `server`, sysctl, nftables, fail2ban, sshd with the lockout guard), downloads and verifies the binary, then hands over to dermaga running as `server`. `install/install_test.go` runs it against a fake host (stub commands in `PATH`, a temporary root, a file as the terminal).

### Frontend (`ui/`)
- `ui/src/routes/`: SvelteKit 3 application routes (`/` Home, or the first steps while there is no app; `/projects`, `/projects/[id]/*` [Parts, Shared variables, Settings], `/deployments`, `/domains`, `/activity`, `/server`, `/apps/new`, `/apps/[id]/*` [Overview, Deployments, Logs, Variables, Domains, Advanced], `/databases/[id]/*` [Overview, Variables, Volumes, Logs, Advanced], `/settings/*` [General, Security, Sessions, GitHub, Defaults, Health, Updates], `/login`, `/two-factor`). `src/routes/+layout.svelte` holds the shell: sidebar from 1024 px, icon rail from 640 px, top row and bottom bar below that.
- `ui/src/lib/`: `#lib/*` import-mapped UI primitives (`bits-ui`, `tailwind-variants`), reusable atoms/molecules/organisms built with Svelte 5 runes (`$state`, `$derived`, `$props`) and snippets (`{#snippet ...}`).
- `ui/src/app.css`: Tailwind CSS v4 CSS-first styling using `@import "tailwindcss";` and self-hosted `@fontsource-variable/figtree` / `@fontsource-variable/geist-mono` fonts without external requests.
- `ui/vite.config.ts`: Unified SvelteKit 3 configuration with `@sveltejs/adapter-static` generating static SPA assets for Go `embed.FS`.

---

## 4. Data and files

### 4.1 Directory layout and permissions

Dermaga strictly follows the XDG base directory specification for user `server`. All created directories are mode `0700`, and sensitive files are mode `0600`.

| Path | Purpose | Persistence | Permissions |
| ---- | ------- | ----------- | ----------- |
| `~/.local/share/dermaga/dermaga.db` | Primary SQLite database (WAL mode) | Persistent | 0600 file |
| `~/.config/dermaga/master.key` | Master encryption key (AES-256-GCM), kept separate from DB | Persistent | 0600 file |
| `~/.cache/dermaga/mirrors/<app>.git` | Bare Git mirrors for builds | Rebuildable (cache) | 0700 dir |
| `~/.cache/dermaga/builds/<app>/<deploy-id>` | Ephemeral build contexts (`git archive` export) | Temporary (cleaned post-build and at startup) | 0700 dir |
| `$XDG_RUNTIME_DIR/dermaga/` | Runtime directory (`panel.sock`, `daemon.sock`); managed by systemd user unit via `RuntimeDirectory=dermaga` | Ephemeral (tmpfs) | 0700 dir, 0600 sockets |
| `~/.local/share/dermaga/traefik/dynamic/` | Generated Traefik dynamic configurations (`.yml` holding JSON) | Managed files | 0700 dir, 0600 files |
| `~/.local/share/dermaga/traefik/dynamic/vps-setup-bridge.yml` | Only while moving from vps-setup.sh: the old containers' routes (`dermaga migrate bridge`, DEC-49); no dermaga marker, so the reconciler reports it and leaves it alone | Written by the command, removed by it when no labelled container is left | 0600 |
| `~/.local/share/dermaga/traefik/acme.json` | ACME certificates stored by Traefik | Persistent | 0600 file |
| `~/.local/share/dermaga/traefik/dynamic/01-panel.yml` | The panel route (`PNL-1`, `PNL-2`, DEC-53): panel domain to the relay, `default-headers@file` plus the CSP, login router with its own rate limit; written with proof by the domain watcher (`deploy.SyncPanel`) | Managed file | 0644 |
| `~/.config/systemd/user/dermaga.service.d/90-test-dns.conf` | Test only (DEC-44): `DERMAGA_DNS_RESOLVER` / `DERMAGA_ACME_CA`, from `test/vm/setup_pebble.sh` or the installer's `DNS_RESOLVER` / `ACME_CA` config keys; `doctor` warns while it exists | VM only | 0644 |
| `~/.local/share/dermaga/traefik/traefik.yml` | Traefik static configuration (JSON), written by the reconciler | Managed file | 0644 file |
| `~/.config/containers/systemd/traefik.container` | Traefik Quadlet unit; the directory `~/.local/share/dermaga/traefik` is mounted at `/etc/traefik`, `dynamic/` read-only on top | Managed file | 0644 file |
| `~/.config/systemd/user/traefik-http.socket`, `traefik-https.socket` | User-manager sockets owning TCP 80 and TCP+UDP 443 (`HOST-6`) | Managed files | 0644 files |
| `~/.config/systemd/user/dermaga.service` | The daemon's user unit, written by the installer | Installer file | 0644 file |
| `~/.local/share/dermaga/env/databases/<name>.env` | Extra runtime variables of a database (`DB-5`); in a subfolder, so the clean-up of release env files skips it | Managed file | 0600 file |
| `~/.config/containers/systemd/db-<name>.container`, `vol-db-<name>-data.volume` | A database's units (`DB-3`); without `[Install]` while the database is stopped, so it stays stopped after a reboot | Managed files | 0644 files |
| Podman secret `dg-db-<name>-password` | A database's password, mounted at `/run/secrets/postgres-password` (DEC-56) | Managed, rebuilt from the encrypted credentials | Podman's secret store |
| `~/.local/share/dermaga/uploads/<upload-id>.part` | The received bytes of an upload (`VOL-9`, `DB-10`); removed when it ends, after 24 h without a part, or at start when no upload owns it | Temporary | 0700 dir, 0600 files |
| `~/.local/share/dermaga/pre-restore/<database-id>.dump` | The last pre-restore dump of a database (`DB-10`); replaced only by a complete one, deleted with the database | Persistent | 0700 dir, 0600 files |
| `~/.config/systemd/user/dg-job-<job-id>.timer`, `.service` | A scheduled job's timer (`OnCalendar=`, `Persistent=true`) and the oneshot service that runs `dermaga job run <id>` (`JOB-6`); none for a Manual job | Managed files | 0644 files |
| `~/.local/bin/dermaga` | The binary, owned by `server` so the panel can replace it (`UPD-2`) | Installer file | 0755 file |
| `~/.local/bin/dermaga.previous` | The binary that ran before the last update (or the newer one after `dermaga update rollback`) | Written by the update job | 0755 file |
| `~/.local/bin/dermaga.new` | A verified download waiting for the update job; removed when the job installs it or by the next daemon start | Temporary | 0755 file |
| `~/.local/share/dermaga/dermaga.db.before-<version>` | Copy of the database taken (`VACUUM INTO`, checked with `integrity_check`) right before `<version>` migrated it; the newest 3 are kept (DEC-47) | Persistent | 0600 file |
| `~/.local/share/dermaga/pictures/<app id>` | The picture of a website, served only after sign-in (DEC-65) | Managed: replaced by the daemon, removed with the app | 0600 file in a 0700 directory |
| `~/.local/share/dermaga/update-result.json` | How the last update job ended; the daemon records it in the audit log and in `settings` and removes the file | Temporary | 0600 file |
| `/etc/ssh/sshd_config.d/00-dermaga.conf`, `/etc/nftables.conf` (table `inet dermaga`), `/etc/fail2ban/jail.d/90-dermaga.local`, `/etc/sysctl.d/90-dermaga.conf`, other `/etc/**/90-dermaga*` files | Host hardening (`HOST-2`–`HOST-5`) | Installer files (root) | 0644 / 0755 |

Settings written by the installer (`dermaga install-settings`, `INST-6`): `ssh_address`, `ssh_port`, `ssh_login_key_fingerprint`. `dermaga panel` builds the laptop command from them.

Mounting note: Traefik mounts `~/.local/share/dermaga/traefik/dynamic/` as a directory mount into `/etc/traefik/dynamic/` (never bind-mounting individual files, which breaks inotify on atomic renames; verified in [EVIDENCE.md §6](evidence/M0/EVIDENCE.md#6-spike-33-traefik-file-provider-atomic-rename-error-handling-and-verify-router)). All dynamic configuration updates write to a temporary file in the same directory, `fsync`, and atomically `rename` into place.

### 4.2 SQLite schema

The database schema uses text primary keys formatted as ULIDs (or SHA-256 hashes for session tokens, and autoincrement integers for audit logs and migrations), strict foreign key constraints, UTC ISO 8601 timestamps, and encrypted text columns for secrets.

```sql
-- Migration 0001_init.sql

CREATE TABLE schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,                      -- e.g. "hook_domain", "github_app_id", "admin_totp_enabled"
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE apps (
    id TEXT PRIMARY KEY,                       -- e.g. "app_01j7..." (ULID)
    name TEXT NOT NULL UNIQUE,                 -- e.g. "web-landing" (SEC-17 validated)
    repo_owner TEXT NOT NULL,                  -- e.g. "org-name"
    repo_name TEXT NOT NULL,                   -- e.g. "web-landing"
    branch TEXT NOT NULL DEFAULT 'main',
    containerfile_path TEXT NOT NULL DEFAULT 'Containerfile', -- APP-7
    build_context TEXT NOT NULL DEFAULT '.',   -- APP-7
    command TEXT,                              -- Optional custom start command; NULL uses image CMD
    port INTEGER NOT NULL,                     -- Required, no guessed default (WIZ-3, APP-5)
    health_type TEXT NOT NULL CHECK (health_type IN ('http', 'cmd', 'none')), -- APP-5 (no guessed default)
    health_path TEXT,                          -- HTTP request path when health_type = 'http'
    health_cmd TEXT,                           -- Container command when health_type = 'cmd'
    health_timeout_sec INTEGER NOT NULL DEFAULT 30, -- APP-5
    env_encrypted TEXT NOT NULL DEFAULT '',    -- Runtime env vars (APP-1, AES-256-GCM encrypted JSON)
    build_env_encrypted TEXT NOT NULL DEFAULT '', -- Build-time env vars (APP-1, AES-256-GCM encrypted JSON, passed via --build-arg)
    auto_deploy INTEGER NOT NULL DEFAULT 1,    -- APP-8
    active_release_id TEXT,                    -- FK to deployments.id
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE domains (
    id TEXT PRIMARY KEY,                       -- e.g. "dom_01j7..." (ULID)
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    domain TEXT NOT NULL UNIQUE,               -- Hostname (never the panel domain or a hook domain, APP-2, DEC-54)
    is_primary INTEGER NOT NULL DEFAULT 0,     -- Exactly one primary domain per app
    redirect_to TEXT,                          -- Optional target for 301 redirects (e.g. redirect alias -> primary, or www <-> apex)
    path_prefix TEXT,                          -- Optional path prefix (APP-2)
    strip_prefix INTEGER NOT NULL DEFAULT 0,   -- Whether to strip path_prefix before forwarding to app
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE deployments (
    id TEXT PRIMARY KEY,                       -- e.g. "dep_01j7..." (ULID)
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    release_number INTEGER NOT NULL,
    status TEXT NOT NULL CHECK (status IN (
        'queued', 'building', 'starting', 'probing', 'switching',
        'active', 'inactive', 'failed', 'cancelled', 'superseded'
    )),                                        -- DEP-5, DEP-6, DEP-9
    trigger TEXT NOT NULL,                     -- push, manual, rollback
    commit_hash TEXT NOT NULL,
    commit_message TEXT NOT NULL,
    env_snapshot_encrypted TEXT NOT NULL,      -- Encrypted JSON runtime config snapshot: runtime env, port, health check, command (DEP-4)
    build_logs TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    finished_at TEXT,
    UNIQUE(app_id, release_number)
);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,                       -- SHA-256 hash of session token (SEC-7)
    user_id TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',       -- Truncated User-Agent (migration 0002, ADM-5)
    last_seen_at TEXT NOT NULL DEFAULT '',     -- Throttled <= 1/min (migration 0002, ADM-5)
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    origin TEXT NOT NULL CHECK (origin IN ('panel', 'webhook', 'server_command', 'daemon')), -- AUD-1
    app_id TEXT REFERENCES apps(id) ON DELETE SET NULL, -- Filterable by app; NULL for global events (AUD-2)
    event TEXT NOT NULL,                       -- login, deploy, env_change, rollback, restart, secret_copy, update, etc.
    actor TEXT NOT NULL,                       -- Admin username, webhook delivery ID, or system
    description TEXT NOT NULL,                 -- Short human-readable summary (AUD-1)
    details TEXT NOT NULL DEFAULT '{}',         -- Structured JSON payload (secrets redacted)
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- Migration 0003_github.sql

CREATE TABLE github_installations (
    id INTEGER PRIMARY KEY,                    -- GitHub App installation ID
    account_login TEXT NOT NULL,
    account_type TEXT NOT NULL,                -- User or Organization
    repository_selection TEXT NOT NULL DEFAULT 'selected', -- all or selected
    suspended_at TEXT,                         -- NULL unless suspended (GHA-7)
    html_url TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE github_repositories (
    id INTEGER PRIMARY KEY,                    -- GitHub repository ID
    installation_id INTEGER NOT NULL REFERENCES github_installations(id) ON DELETE CASCADE,
    full_name TEXT NOT NULL UNIQUE,            -- owner/repo
    owner TEXT NOT NULL,
    name TEXT NOT NULL,
    private INTEGER NOT NULL DEFAULT 0,
    default_branch TEXT NOT NULL DEFAULT 'main',
    html_url TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE webhook_deliveries (
    delivery_id TEXT PRIMARY KEY,              -- X-GitHub-Delivery (SEC-13)
    event TEXT NOT NULL,
    action TEXT NOT NULL DEFAULT '',
    repository_full_name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,                      -- accepted, ignored, duplicate, rejected
    received_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- Migration 0004_m6_apps_deploy.sql

ALTER TABLE apps ADD COLUMN health_consecutive INTEGER NOT NULL DEFAULT 3;
ALTER TABLE apps ADD COLUMN memory_limit TEXT NOT NULL DEFAULT '512m';
ALTER TABLE apps ADD COLUMN cpu_limit TEXT NOT NULL DEFAULT '1.0';
ALTER TABLE apps ADD COLUMN pids_limit INTEGER NOT NULL DEFAULT 128;
ALTER TABLE apps ADD COLUMN read_only_root INTEGER NOT NULL DEFAULT 0;
ALTER TABLE apps ADD COLUMN add_capabilities TEXT NOT NULL DEFAULT '';

ALTER TABLE deployments ADD COLUMN error_message TEXT NOT NULL DEFAULT '';
ALTER TABLE deployments ADD COLUMN image_ref TEXT NOT NULL DEFAULT '';

-- Migration 0005_m7_releases.sql (DEP-4, DEC-32; full text in internal/store/migrations/)

CREATE TABLE env_versions (
    id TEXT PRIMARY KEY,                       -- "env_<hex>"
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    version INTEGER NOT NULL,                  -- 1, 2, 3 ... per app; rows are never updated
    env_encrypted TEXT NOT NULL,               -- AES-256-GCM, same column binding as apps.env_encrypted
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE(app_id, version)
);
-- each existing app's env_encrypted becomes its version 1
ALTER TABLE apps ADD COLUMN env_version_id TEXT REFERENCES env_versions(id); -- current version
ALTER TABLE apps ADD COLUMN watch_paths TEXT NOT NULL DEFAULT '';             -- APP-8 (M7b)
-- deployments rebuilt (SQLite cannot alter a CHECK): status gains 'rolled_back', plus
--   env_version_id TEXT REFERENCES env_versions(id) ON DELETE SET NULL,
--   runtime_config TEXT NOT NULL DEFAULT '',   -- JSON without secrets: port, health, command, limits
--   source_deployment_id TEXT,                 -- the release a rollback restores
--   env_snapshot_encrypted keeps pre-0005 data until the daemon converts it to an env version

-- Migration 0006_m8_domains.sql (APP-2, TLS-2, TLS-3, DEC-38)

ALTER TABLE domains ADD COLUMN dns_verified_at TEXT;    -- DNS check passed once; NULL = not routed yet
ALTER TABLE domains ADD COLUMN cert_requested_at TEXT;  -- last time the domain entered the route
ALTER TABLE domains ADD COLUMN cert_failed_at TEXT;     -- order failed without a certificate: out of the route
ALTER TABLE domains ADD COLUMN cert_error TEXT NOT NULL DEFAULT '';  -- Traefik's error text for it
-- domains that exist at the upgrade are marked verified and requested, so they stay routed

-- Migration 0007_m8_routing.sql (APP-3, APP-4, DEC-42, DEC-43)

ALTER TABLE apps ADD COLUMN routing TEXT NOT NULL DEFAULT '{}';
-- store.AppRouting as JSON: own_headers + headers [{name, value}] ('' removes the header), compress,
-- rate_limit ('default' | 'custom' | 'off') + rate_average/rate_burst, basic_auth [{username, hash}]
-- (bcrypt cost 5; never sent to the panel), ip_allowlist, max_body_mb (0 = none, at most 32).
-- '{}' = the defaults (server headers, compression on, server rate limit), so existing apps get them.
-- The server defaults are one setting, key 'defaults' (deploy.Defaults as JSON; missing = built-in).

-- Migration 0008_m14_projects.sql (PRJ-1, PRJ-3, PRJ-4, PRJ-5)

CREATE TABLE IF NOT EXISTS projects (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS environments (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE RESTRICT,
    name TEXT NOT NULL DEFAULT 'production',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE(project_id, name)
);
-- Seeds 'Default' ('prj_default') and its hidden 'production' environment ('env_default').
-- ALTER TABLE apps ADD COLUMN environment_id TEXT REFERENCES environments(id) ON DELETE RESTRICT;
-- Backfills existing apps to 'env_default' and enforces non-null environment_id via BEFORE INSERT / BEFORE UPDATE triggers.

-- Migration 0009_m15_images_volumes.sql (IMG-1..IMG-5, VOL-1..VOL-7)
-- ALTER TABLE apps ADD COLUMN source_type TEXT NOT NULL DEFAULT 'github' (trigger: 'github' | 'image');
-- ALTER TABLE apps ADD COLUMN image_ref TEXT NOT NULL DEFAULT '';
-- ALTER TABLE apps ADD COLUMN image_digest TEXT NOT NULL DEFAULT '';
-- CREATE TABLE volumes (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL);
-- CREATE TABLE app_volumes (id TEXT PRIMARY KEY, app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
--   volume_id TEXT NOT NULL UNIQUE REFERENCES volumes(id) ON DELETE RESTRICT, mount_path TEXT NOT NULL,
--   created_at TEXT NOT NULL, UNIQUE(app_id, mount_path));

-- Migration 0010_m16_databases.sql (DB-1..DB-9, DEC-56)

CREATE TABLE databases (
    id TEXT PRIMARY KEY,
    environment_id TEXT NOT NULL REFERENCES environments(id) ON DELETE RESTRICT,
    name TEXT NOT NULL UNIQUE,
    engine TEXT NOT NULL,
    version TEXT NOT NULL,
    major_version INTEGER NOT NULL,
    image_ref TEXT NOT NULL,
    image_digest TEXT NOT NULL,
    is_custom_image INTEGER NOT NULL DEFAULT 0 CHECK (is_custom_image IN (0, 1)),
    volume_id TEXT NOT NULL UNIQUE REFERENCES volumes(id) ON DELETE RESTRICT,
    mount_path TEXT NOT NULL,
    desired_state TEXT NOT NULL CHECK (desired_state IN ('running', 'stopped')),
    credentials_encrypted TEXT NOT NULL CHECK (credentials_encrypted != ''),
    env_encrypted TEXT NOT NULL DEFAULT '',
    memory_limit TEXT NOT NULL DEFAULT '512m',
    cpu_limit TEXT NOT NULL DEFAULT '1.0',
    pids_limit INTEGER NOT NULL DEFAULT 256,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE (id, engine)
);

-- A trigger instead of a CHECK: a later migration adds an engine by replacing it, without a table rebuild.
CREATE TRIGGER databases_valid_engine_insert
BEFORE INSERT ON databases
FOR EACH ROW
WHEN NEW.engine NOT IN ('postgres')
BEGIN
    SELECT RAISE(ABORT, 'databases.engine is not supported');
END;

CREATE TRIGGER databases_engine_immutable
BEFORE UPDATE OF engine ON databases
FOR EACH ROW
WHEN NEW.engine IS NOT OLD.engine
BEGIN
    SELECT RAISE(ABORT, 'databases.engine cannot change');
END;

-- The link repeats the engine (kept true by the composite key), so UNIQUE gives one database per engine and app (DB-6).
CREATE TABLE app_database_links (
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    database_id TEXT NOT NULL,
    engine TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (app_id, database_id),
    UNIQUE (app_id, engine),
    FOREIGN KEY (database_id, engine) REFERENCES databases(id, engine) ON DELETE RESTRICT
);
-- credentials_encrypted: {username, password, database}; env_encrypted: extra variables (both AES-256-GCM, DB-4, DB-5).
-- A release of a linked app points at its own env_versions row with the merged variables (DB-6, DEC-56).

-- Migration 0011_m17_umimaclean.sql (NET-2, VOL-8, APP-13); apps.command (APP-12) exists since 0001.
-- ALTER TABLE apps ADD COLUMN internal_only INTEGER NOT NULL DEFAULT 0 CHECK (internal_only IN (0, 1));
-- ALTER TABLE app_volumes ADD COLUMN read_only INTEGER NOT NULL DEFAULT 0 CHECK (read_only IN (0, 1));
-- CREATE TABLE env_references (app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE, var_name TEXT NOT NULL,
--   target_kind TEXT NOT NULL, target_id TEXT NOT NULL, field TEXT NOT NULL, created_at TEXT NOT NULL,
--   PRIMARY KEY (app_id, var_name));  -- target_kind/field checked by triggers: database host|port|user|password|
--   database|url, app address|host|port. A release with references keeps its resolved values like a linked one.

-- Migration 0012_m17_uploads_jobs.sql (VOL-9, DB-10, JOB-1..JOB-7).
-- CREATE TABLE uploads (id TEXT PRIMARY KEY, target_kind TEXT NOT NULL CHECK (target_kind IN ('volume', 'restore')),
--   target_id TEXT NOT NULL, file_name TEXT NOT NULL, file_size INTEGER NOT NULL CHECK (file_size > 0), file_mtime TEXT NOT NULL,
--   received INTEGER NOT NULL DEFAULT 0 CHECK (received >= 0 AND received <= file_size), options TEXT NOT NULL DEFAULT '{}',
--   status TEXT NOT NULL CHECK (status IN ('receiving', 'processing', 'done', 'failed', 'cancelled')),
--   last_error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
-- CREATE UNIQUE INDEX uploads_one_active ON uploads(target_kind, target_id) WHERE status IN ('receiving', 'processing');
-- CREATE TABLE db_restores (id TEXT PRIMARY KEY, database_id TEXT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
--   file_name, file_size, options, status ('running'|'succeeded'|'failed'|'cancelled'), output (last 64 KiB, password
--   masked), pre_dump_bytes, started_at, finished_at);  -- the last 20 per database
-- CREATE TABLE jobs (id TEXT PRIMARY KEY, app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE, name TEXT NOT NULL,
--   command TEXT NOT NULL, schedule TEXT NOT NULL, time_limit_sec INTEGER NOT NULL DEFAULT 600 CHECK (time_limit_sec
--   BETWEEN 1 AND 86400), created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE (app_id, name));  -- at most 20 per app
-- CREATE TABLE job_runs (id TEXT PRIMARY KEY, job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
--   trigger ('schedule'|'manual'), status ('running'|'succeeded'|'failed'|'timed_out'|'skipped'), started_at, finished_at,
--   exit_code, output);  -- the last 50 per job; a skipped run's output is the reason
-- Times are stored as fixed-width UTC text (2006-01-02T15:04:05.000000000Z), so they sort as text.

-- Migration 0020_v018_parity.sql (PRJ-3, RUN-4, APP-17, DEP-9, GHA-5): ADD COLUMN only.
-- ALTER TABLE projects ADD COLUMN color TEXT NOT NULL DEFAULT '';  -- store.ProjectColors; '' = by the name rule
-- ALTER TABLE apps ADD COLUMN description TEXT NOT NULL DEFAULT ''; ALTER TABLE volumes ADD COLUMN description ...;
-- ALTER TABLE apps ADD COLUMN desired_state TEXT NOT NULL DEFAULT 'running' CHECK (desired_state IN ('running', 'stopped'));
-- ALTER TABLE apps ADD COLUMN unit_name TEXT NOT NULL DEFAULT ''; -- filled with apps.name, never changes
-- ALTER TABLE apps ADD COLUMN health_interval_sec ..., health_try_timeout_sec INTEGER NOT NULL DEFAULT 0; -- 0 = built in
-- ALTER TABLE deployments ADD COLUMN steps TEXT NOT NULL DEFAULT ''; -- JSON of deploy.Step; '' = before 0020
-- ALTER TABLE deployments ADD COLUMN triggered_by TEXT NOT NULL DEFAULT ''; -- GitHub login or panel user
-- ALTER TABLE github_repositories ADD COLUMN pushed_at TEXT NOT NULL DEFAULT '';

-- Migration 0021_v018_database_settings.sql (DB-5): cache_memory, max_connections and local_port on databases.
-- Migration 0022_v018_session_ip.sql (ADM-5): ALTER TABLE sessions ADD COLUMN ip TEXT NOT NULL DEFAULT '';
-- Migration 0023_v018_project_networks.sql (NET-1, NET-3, PRJ-5): ADD COLUMN and indexes only. shown_name on apps and
-- databases, unique per environment; projects.network (shared | leaving | own) and projects.network_note (JSON);
-- apps.moved. apps.name is no longer read; databases.name is the unit name, like apps.unit_name.
-- Migration 0024_v018_web_names.sql (NET-3): web_name on apps and databases, 1 for every part from before v0.18.
```

---

## 5. Flows

### 5.1 Installation & Bootstrap Flow
`curl -fsSL https://github.com/r3p-dev/dermaga/releases/download/<tag>/install.sh | sudo bash`. The
release workflow stamps the tag into `install.sh`; answers come from `/dev/tty`.

1. **Preflight** (`INST-2`, `INST-8`): root, Debian 13, x86_64/arm64, systemd, sshd started by `ssh.service`
   (not `ssh.socket`), nothing but our own sockets on :80/:443.
2. **Questions** (`INST-3`–`INST-6`, `INST-13`, `INST-14`, `HOST-7`): the login key (keys of root and the sudo user, the one
   used for this login marked from sshd's `Accepted publickey … from IP port PORT` line; or a pasted
   key), the SSH port (default 4222); then the release binary is downloaded and verified into a
   temporary directory; the public address (asked only when the default-route interface has no public
   IPv4); the panel domain (`--domain`, `PANEL_DOMAIN`), checked with that binary's `check-domain`
   (A = this server, any AAAA = this server) before anything changes, and the optional Let's Encrypt
   e-mail; sudo with a password (recommended); one password of at least 12 characters, typed twice
   without echo, or with `--yes` the first line of `PANEL_PASSWORD_FILE`, which is deleted at once. A
   re-run reads the existing admin password and panel domain with `install-state` (read-only, no
   migration) and asks for neither, nor for a sudo password that exists. `--config FILE --yes` answers
   them for the VM harness (`INST-4`); the test-only keys `DNS_RESOLVER` and `ACME_CA` (DEC-44) go to
   the DNS check and to the `dermaga.service` drop-in, with a warning.
3. **Plan and confirmation** (`INST-7`). Nothing changes before this.
4. **Host** (`HOST-1`–`HOST-6`): packages; nftables table `inet dermaga` with the old *and* new SSH
   ports (validated with `nft -c`, loaded with `start`/`reload`, never `restart`; tables the replaced
   `/etc/nftables.conf` declared, such as vps-setup.sh's `inet vps_filter`, are deleted once dermaga's is live); sysctl, zram,
   journald, coredump, unattended upgrades, clock, `multi-user.target` → `network-online.target`;
   user `server` (subids, cgroup delegation, key, sudo, lingering, `containers.conf`); fail2ban.
5. **dermaga** (`INST-9`, `INST-11`; `INST-10` removed, DEC-23): the binary for the architecture is downloaded with
   `checksums.txt` from the same release and installed to `~server/.local/bin/dermaga` only when its
   SHA-256 matches (`SEC-22`); settings are stored (address, port, key, panel domain, e-mail); the user unit
   `dermaga.service` is enabled and started; the password goes to `chpasswd` (sudo) and to
   `dermaga admin set-password` (panel) on stdin only, never in an argument, the environment or a file. On start the daemon's reconciler writes Traefik's
   units and static config and starts the sockets and Traefik without blocking (`DEP-10`). The
   installer waits for Traefik, then shows `dermaga doctor`.
6. **Lockout guard** (`LOCK-1`–`LOCK-5`, DEC-19), see §6.5.
7. **Summary** (`INST-12`): the output of `dermaga panel` (the panel URL `https://<panel domain>`,
   the laptop command and "Lost this? Run `dermaga panel` on the server.").

### 5.2 First Login & GitHub Connection Flow
1. Operator opens `https://<panel domain>` and logs in with the password chosen in the installer (`INST-14`). There is no setup mode (`SETUP-1`–`SETUP-3` removed, DEC-52).
2. Until TOTP is on, every page shows a reminder with "Set up" linking to Settings → Security (`ADM-7`); on Home it is the first row of "Worth doing" (or the tip of the first run) and links to `/two-factor`, the guided setup page. "Not now" hides the reminder until the next page load; `doctor` warns too.
3. No other domain is needed (`GHA-9`, DEC-54). **Settings → GitHub** asks for the panel domain first ("Set the panel domain" switches to **Settings → Panel**) and, opened through the SSH tunnel, links to `https://<panel domain>/settings?tab=github`: GitHub sends the browser back to the address in the manifest.
4. In **Settings → GitHub** (`GHA-1`) on the panel domain, the panel renders a guided GitHub App Manifest creation form with `url` `https://<panel domain>`, `redirect_url` `https://<panel domain>/settings/github/callback` and `setup_url` `https://<panel domain>/settings/github/install-callback`, carrying a single-use session-bound `state` CSRF parameter.
5. Operator submits form to GitHub; GitHub redirects back with temporary `code` and `state`.
6. Dermaga daemon validates `SEC-3` Host/Origin and the single-use `state`, exchanges `code` via `POST /app-manifests/{code}/conversions` using `X-GitHub-Api-Version: 2026-03-10` (`DEC-09`).
7. Dermaga generates a cryptographically secure 32-byte secret and configures the webhook URL (`https://<panel domain>/hooks/github-app`, stored as `github_webhook_url`, the App's origin as `github_app_origin`) and secret on GitHub via `PATCH /app/hook/config` using App RS256 JWT (`content_type: "json"`, `GHA-1`). Private key, client secret, and webhook secret are stored AES-256-GCM encrypted (`GHA-4`, `SEC-9`).
8. Operator installs the App on GitHub (`GHA-3`) and is redirected back to `/settings/github/install-callback`, which syncs installations and repositories and redirects to `/settings?tab=github`.

### 5.3 Webhook Intake Flow
1. GitHub sends delivery to `https://<panel domain>/hooks/github-app` (an rc.6 server: its hook domain until Settings → Panel moves it, `GHA-9`).
2. Traefik accepts request on socket-activated port 443; routes traffic to `hook-relay` container.
3. `hook-relay` proxies raw HTTP stream to `$XDG_RUNTIME_DIR/dermaga/panel.sock`, which hands `/hooks/github-app` for the panel domain or the hook domain to the webhook handler.
4. Dermaga daemon reads payload bounded by `http.MaxBytesReader` (25 MiB cap).
5. Daemon verifies `X-Hub-Signature-256` HMAC in constant time against stored webhook secret (`SEC-11`).
   - On mismatch: logs delivery ID, event, and "signature mismatch" only; terminates request (never logs expected signature or payload to prevent oracle attacks, verified in [EVIDENCE.md §5.4](evidence/M0/EVIDENCE.md#54-negative-hmac-replay-check--oracle-prevention-rule)).
6. Daemon dedupes on `X-GitHub-Delivery` (`SEC-13`; GitHub's Redeliver keeps the same ID, so a redelivery is accepted and not processed again) and answers `202`.
7. For `push`, the handler builds a `webhook.Push` (ref, commit, head message, `deleted`, changed files from `commits[].added/modified/removed`) and calls `deploy.Engine.HandlePush` (`internal/deploy/push.go`, `APP-8`, DEC-37). The file list is nil when the payload cannot say: no commits, a commit without file lists, or GitHub's 2048-commit cap reached.
8. `HandlePush`, for every app built from that repository (names compared case-insensitively), in order: another ref → ignored ("the app deploys from main"; a deleted other ref is skipped silently); its own branch deleted → ignored, the live release keeps running; deploy on push off → ignored; files listed and none matches the watch paths → ignored; the commit already queued, in progress or live for the app → ignored (use Redeploy); otherwise `Enqueue(app, "push", sha, message)`, which applies `DEP-5` (one build server-wide, the newest queued trigger per app wins, older ones become `superseded`, a running build is never cancelled). Every outcome is an Activity entry (`push_deploy` or `push_ignored` with the plain reason); Settings → GitHub shows the newest `push_ignored` under "Last ignored push". Pushes to repositories no app uses leave no trace.

Watch paths (`APP-8`, `internal/deploy/watchpaths.go`): one `path.Match` glob per line relative to the repository root; a trailing `/` means everything under that folder (the folder part may itself be a glob, `services/*/`); `*` stays within one folder; empty means every push. `PATCH /api/apps/{id}` validates them (`NormalizeWatchPaths`: valid pattern, no leading `/`, no `..`, no `//`, ≤ 50 lines of ≤ 256 characters) and stores them trimmed, one per line; `auto_deploy` and `watch_paths` left out of the request stay unchanged.

The app page refreshes `GET /api/apps/{id}` every 3 s while the browser tab is visible (`UI-7`), so a deployment a push started appears without a reload; only the app data is replaced, never the settings form being edited. The open build log keeps its SSE stream. `GET /api/deployments/{id}` returns a single deployment record including `build_logs` and `startup_logs` (capped to 200 lines and 64 KiB, masked with release secrets).

### 5.4 Blue-Green Deployment Flow (`DEP-1`, `DEP-2`)

```mermaid
sequenceDiagram
    participant E as deploy.Engine
    participant H as Host (systemd, Podman)
    participant F as Route file app-<name>.yml
    participant T as Traefik (verify entrypoint :8099, via rootless netns)

    E->>E: memory check: MemAvailable ≥ the release's memory limit (DEC-35)
    E->>H: build image (queue, DEP-5) — rollback skips this, reusing the release's image
    E->>H: write env file (0600) + Quadlet unit r(N+1) (RunInit, DEC-34), dry-run, start
    E->>H: health check until healthy (APP-5); live release r(N) keeps serving
    E->>F: main → r(N), verify router (token A) → r(N+1)
    E->>T: GET host with X-Dermaga-Verify: A, until A comes back
    E->>F: main → r(N+1), verify router (token B) → r(N+1)  (one file)
    E->>T: GET with B until B comes back ⇒ main router moved too
    E->>F: main → r(N+1) only
    E->>E: FinishSwitch: r(N+1) live, r(N) previous / rolled back
    E->>H: wait 10 s (drain), stop r(N), remove its unit and env file
    E->>H: retention: remove images outside live + last 5 (DEP-4)
```

1. **Memory check** (owner decision, DEC-35): before the build and again before the start, `MemAvailable` from `/proc/meminfo` must be at least the release's memory limit; otherwise the deploy fails with both numbers and the live release keeps serving. `GET /api/apps/{id}/memory-check` lets the deploy dialog show this up front.
2. **Release command (`v0.17.0`):** if `release_command` is set and `dep.Trigger != "rollback"`, `Engine.runReleaseCommand` runs a one-off container (`podman run --rm --name app-<name>-r<N>-release --network <quadlet.EffectiveNetwork> --pids-limit=<quadlet.EffectivePidsLimit> --memory=<...> --cpus=<...> --label dermaga.managed=true --label dermaga.app=<app> --label dermaga.release=<N> --label dermaga.kind=release-command --env-file <release-env> <image> <args...>`) with **no volumes mounted**, **before** starting the candidate and switching traffic (blue-green) or **before** draining/stopping the old container (recreate). Timeout defaults to 10 min using `RunInterruptible` (tagged-PGID stop) followed by `podman rm -f`. Failure stores capped/masked output in `deployments.startup_logs` and leaves the live release running. Rollbacks always skip the release command.
3. **Failed-start logs (`v0.17.0`):** in `failRelease` (when `!cancelled` and `startup_logs` is not already populated by a failed release command), dermaga captures up to 200 lines / 64 KiB of `journalctl --user -u app-<name>-r<N>.service` before candidate cleanup, masks it with release secrets, and stores it in `deployments.startup_logs`.
2. **Build** (`DEP-5`, `DEP-7`, `DEP-8`, `SEC-9`): unchanged from M6.
3. **Start** next to the live release: names, units, containers and env files carry the release number (`app-<name>-r<N>`), and nothing publishes a host port, so two releases never collide. Units run with `RunInit=true` (DEC-34).
4. **Health** (`APP-5`): as in M6, from the release's own runtime config.
5. **Switch with proof** (DEC-33): three atomic writes of the route file; after each of the first two the engine asks Traefik for the primary domain (+ path prefix) with a fresh random token in `X-Dermaga-Verify`, through `dermaga probe` in the rootless netns to Traefik's internal plain-HTTP `verify` entrypoint (`traefik:8099`; the verify router listens only there). Only the verify router answers with that token as a response header (its first middleware), so seeing token A proves Traefik loaded the candidate service and reaches it (not 502/503/504); seeing token B proves the file that also moved the main router is loaded (Traefik loads a file as a whole). The third write drops the verify router. Each step has a 30 s timeout. Any failure before the third write puts the live-only route back and removes the candidate (`DEP-2`). From the switch on, cancellation no longer applies: a switch completes or is undone, never cut halfway.
6. **Drain** (`DEP-1`): 10 s, then the old release is stopped; its unit and env file are removed, its image stays for rollback. Requests longer than 10 s on the old release are cut (PRD grace).
7. **Retention** (`DEP-4`): the live release and the newest 5 earlier live releases keep their images; other images are removed unless a retained release shares them (a rollback reuses its source's image). Env versions nobody retained or in flight points at are deleted.

### 5.5 Rollback Flow (`DEP-4`)
1. The Deployments tab offers **Roll back** on releases with `rollback_eligible` (retained set, image and env version present). `GET /api/apps/{id}/rollback-preview` returns the release, the env variable **names** that differ from the current settings (`added`/`removed`/`changed`, values never sent) and the memory check.
2. `POST /api/apps/{id}/rollback` is refused with 409 "Cancel the running build first" while the app has a queued or running build (owner decision), and while another release of the app is starting or switching.
3. A new deployment row (`trigger=rollback`, `source_deployment_id`, the target's image, env version and runtime config) goes through steps 3–7 of §5.4 without a build. The replaced release becomes `rolled_back`. The panel's current environment and settings are not changed; domains, headers and middleware stay app-level (current).

### 5.5a Fresh copy and rename (`DEP-1`, `APP-17`)
`POST /api/apps/{id}/copy` starts the live release again as a new deployment (`trigger=copy`), with the code path of a rollback: same image, env version and settings, no build, no release command.

`POST /api/apps/{id}/rename` changes `apps.name` and `apps.description`. Everything on the host is named after `apps.unit_name`, which is the app's first name and never changes: units, containers, images, env files, the route file, the Git mirror. In Go that name has its own type (`name.Unit`), so using the shown name for a file or unit does not compile. A running app then gets a fresh copy, whose container has two network aliases: the shown name, and the unit name for releases that were started with the old address. Variable references resolve to the unit name for the same reason. Names and unit names of all apps and databases are checked together when a name is chosen.

The project response has the links between its apps and databases in one call, each with the variable that makes the link (`ServiceLink.Variable`); the choices for a reference (`APP-13`) carry the port of each target.

### 5.5b Project networks (`NET-1`–`NET-3`, `PRJ-5`)
| Container | `dg-net-<project>` (`isolate=strict`) | `web` |
| --- | --- | --- |
| Public app | alias: shown name and unit name | yes, without an alias |
| Internal-only app, database | alias: shown name and unit name | no |
| Traefik, `hook-relay` | no | yes |

The network is a Quadlet file `dg-net-<project>.network`, made with the first part of the project and removed with the project. `isolate=strict` is needed: with `isolate=true` a container in a normal network, such as Traefik in `web`, still reaches the project (`test/vm/test_project_networks.sh` proves it, with both weaker settings as controls). At every start the daemon compares the option of each network with `strict` (`doctor.ProjectNetworks`) and reports a difference. Health probes ask the DNS server of the project's network, because `web` no longer knows the names.

**Moving a running server** (`internal/deploy/network_upgrade.go`): `projects.network` goes `shared` → `leaving` → `own`.
1. *Join.* Every part is connected to its project's network and keeps `web` exactly as it is. The daemon does this at its start, also during an update.
2. *Wait* until the update job has succeeded (`update.Manager.Settled`); until then the old version may come back.
3. *Look for links between projects.* Names in variables and start commands, references, database links, and the open connections (`ss` in each container's network namespace) every 15 s for 10 minutes. A project on either side of a link stays `shared`, with the link in `projects.network_note`.
4. *Leave.* One project at a time: databases and internal-only apps leave `web`; public apps leave it and join again without an alias, with the same address, so Traefik's connections stay valid. Connections to an address that is gone are closed with `ss -K`, for that part only; when that is not possible, the part restarts.

Step 3 needs 3 good looks. On a busy server one look can take long, so it goes on after the 10 minutes until it has them, up to 10 tries. A short name in a variable means the part of the app's own project when that has one.

**Names in `web` while a project shares it** (`NET-3`): Podman's name server gives a container the answers of all its networks together, so a name in `web` would also answer an app whose own project has a part with that name. Therefore only a part from before `v0.18.0` (`web_name`) has a name there, its unit name; a part made since has none. Until its project is `own`, `store.refuseNameInWeb` keeps that name free of parts of other projects, for a new part, a rename and a move.

The unit file is always written before the container moves, so a restart at any moment gives the state that is on its way. An error in step 4 puts that project back in `shared`, with the reason in the note, and the others go on. A project found in `leaving` at the start of the daemon continues. `BackToWeb` is the way back: `dermaga update rollback` calls it while the daemon is stopped, before it replaces the binary by one from before `v0.18.0`.

**Moving an app** (`Engine.MoveApp`): one transaction changes the project and removes links and references that would cross; then a fresh copy starts in the new network. When it does not become healthy, a second transaction restores what the first one removed.

### 5.6 Restart Recovery (`DEP-10`)
The startup reconciler runs before the deploy engine. Its first step, `recoverSwitches`, treats the route file as the truth because it is what Traefik serves: if it sends traffic to a release the DB has in `switching`, the switch had reached the main router and the DB adopts that release (the old one becomes previous, or rolled back for a rollback); if it sends traffic elsewhere, the DB's live release wins and the route is rewritten; a leftover verify router is removed by rewriting the file in place (never deleting it, so Traefik always has a route). The existing steps then handle every unit that is not live with the cleanup the engine uses (`deploy.RemoveReleaseUnit`: stop, remove the unit and the release's env file): a release that was live before (`inactive`/`rolled_back`, i.e. it lost its traffic just before the restart, by a recovered switch or during the normal drain) keeps running for the same 10 s drain and is then stopped in the background (`dermaga reconcile` waits for it); any other release (a candidate) goes at once. Env files of releases with neither a live nor a draining unit are removed (a crash between removing a unit and its env file). The live unit is started, unless its image is pinned by digest and missing (DEC-57); units are re-rendered with the same `deploy.ContainerSpecFor` the engine uses. The engine's `Start` then marks remaining in-flight deployments failed, removes the image their own build tagged (never `image_ref`, which for a rollback is the restored release's image) and converts pre-0005 release snapshots into env versions. A release's log is saved to the DB at every stage line (`==>`) and every 2 s in between, so a release adopted after a crash keeps its log up to the crash point.

Traefik's own files (unit, sockets, `traefik.yml`) are rendered by the same reconciler. Each file dermaga owns is
rewritten when it differs; Traefik is restarted only when all of them are dermaga's (otherwise the report says
`TraefikForeign` and the daemon only pre-pulls the image, DEC-49). When the unit changed to an image that is not on
the server yet, the reconciler does not restart Traefik: the daemon pulls the image in the background while the old
Traefik serves, then restarts it (`PullAndRestartTraefik`, DEC-50); `dermaga reconcile` does the same in the
foreground. The running container's image (`podman inspect traefik`) is compared with the pin on every start, so a
pull that failed or was cut off by a daemon restart is finished on the next start; until then `doctor` warns
("traefik image").

Then `deploy.Engine.Start` fails the releases the restart interrupted, removes the images they built, and clears the build scratch folder (`~/.cache/dermaga/builds`: source exports and Quadlet dry-run folders, which a build removes itself when it ends but a crash skips; nothing builds before the worker starts). Removing an app (`APP-9`) removes its route first and stops its releases only after `DrainGrace` (10 s), so another router for the same host (the migration bridge, DEC-49, or a new app) takes over without requests to a stopped container; it also removes its mirror and its folder under the build scratch.

### 5.7 Domains, DNS gate and certificates (`APP-2`, `APP-10`, `TLS-1`–`TLS-5`)

An app has one primary domain, aliases (served like the primary) and redirects (301 to the primary, `www` ↔ apex is
one of them), plus an optional path prefix per host. `deploy.RouteSpecFor` (`internal/deploy/route.go`) turns the
domains into the route for the switch (§5.4), the startup reconciler (§5.6) and panel edits alike (DEC-40); the
renderer gives every host its own router and so its own certificate (DEC-39). HTTP → HTTPS is the `web` entrypoint's
redirect in the static config (unchanged).

- **DNS gate** (`TLS-2`, DEC-38): a domain enters the route only once dermaga's DNS check passed (`dns_verified_at`):
  A = the server's address and no AAAA elsewhere (`access.DNSCheckResult.PointsHere`). New domains are checked when
  they are saved; waiting ones every 5 minutes by the watcher and at once by "Check again". Once verified, a
  domain never leaves the route because of DNS.
- **Failed orders**: Traefik retries every failed order on any dynamic config change (M8 spike), so a routed domain
  **without** a certificate whose newest ACME error in Traefik's log (`journalctl --user -u traefik.service`) is newer
  than `cert_requested_at` gets `cert_failed_at` + `cert_error` and leaves the route; it comes back after an hour or
  on "Check again". A domain with a certificate stays; a failed renewal is a TLS-4 warning.
- **Status** (`TLS-3`, DEC-41, `deploy.DomainStatusOf`): active (in `acme.json`, with expiry), waiting for DNS,
  requesting, or failed (plain reason and fix from `traefik.PlainReason`, the CA's own words, the next retry).
  The panel domain (and an rc.6 hook domain not yet moved) shows active or "no certificate yet" (`TLS-5`; no DNS gate). Certificates with less than
  1/6 of their lifetime left are listed on the dashboard (`certificate_warnings`) and by `doctor` (`TLS-4`).
- **Watcher**: `deploy.Engine.RunDomainWatcher` runs `SyncApp` for every app at start and every minute: DNS gate,
  failed orders, hourly retries, then the route is re-applied with proof when the file differs from what the domains
  say (this is also how a route written by 0.7.0 is brought up to date after an upgrade). Apps whose release is
  starting or switching are skipped that round; the switch renders the current domains itself.

Route edits (`APP-10`, DEC-40): `PUT /api/apps/{id}/domains` validates the whole set (hostname syntax, no wildcard,
`xn--` form for non-ASCII, at most 20, one primary, not the panel domain or the hook domain, not another app's), then
`Engine.ApplyRoute` takes the app lock (waiting up to 4 s while the domain watcher proves a route; otherwise 409 naming the change in progress, DEC-46), writes the new route plus a verify
router to the **live** release, waits for its token through `:8099` (DEC-33) for at most 8 s (`RouteTimeout`; a proof takes 2–3 s because Traefik applies file changes at most every 2 s; with the 4 s wait below the
panel's 15 s write timeout), writes it without the verify router and
only then commits the rows (`store.ReplaceDomains`). If Traefik never answers with the token, the previous file is
written back, the rows stay and the newest Traefik configuration error is returned (502). An app without a live
release just saves the rows. `GET /api/apps/{id}/domains` returns roles, DNS (with the record to create while not
verified) and certificate status; `POST /api/apps/{id}/domains/check` is "Check again".

```mermaid
sequenceDiagram
    participant UI as Domains tab
    participant API as PUT /api/apps/{id}/domains
    participant E as deploy.Engine.ApplyRoute
    participant F as app-<name>.yml
    participant T as Traefik :8099
    participant DB as SQLite
    UI->>API: whole domain set + path prefix
    API->>API: validate, DNS check for new domains
    API->>E: new rows, commit = ReplaceDomains
    E->>F: new routers + verify router (token) → live release
    E->>T: GET primary with X-Dermaga-Verify, until the token comes back
    alt token seen
        E->>F: new routers only
        E->>DB: commit rows
        API-->>UI: 200, statuses
    else timeout
        E->>F: previous bytes
        API-->>UI: 502 with Traefik's error; rows unchanged
    end
```

---

### 5.8 Headers, middleware and server defaults (`APP-3`, `APP-4`, `APP-10`, `APP-11`, `REL-8`)

Every app route references the server defaults by name instead of copying them (DEC-42): `00-global.yml` defines
`default-headers` (the default header list as `customResponseHeaders`), `default-rate-limit` and `default-compress`
(plus `secure`, `vps-setup.sh`'s name for the three), and an app route lists `default-headers@file` unless the app
has its own list, `default-rate-limit@file` unless it has its own limit or none, and `default-compress@file` while
compression is on. The chain order is fixed (DEC-43): headers → allowlist → rate limit → basic auth → buffering →
compress → strip prefix. A default that is off still defines its name as an empty chain, because routes reference it
and Traefik refuses an empty `headers` middleware (DEC-45).

`PUT /api/apps/{id}/headers` and `PUT /api/apps/{id}/middleware` (the tab's two Save buttons) validate their
section, build the new `store.AppRouting` (existing basic-auth users without a new password keep their hash; new
passwords of 12–72 characters are hashed at bcrypt cost 5) and call `Engine.ApplyRoute` with it: the same proof as
a domain change, and `store.SetAppRouting` runs only after Traefik answered. `GET /api/apps/{id}/routing` returns
the app's values with the defaults it falls back to, and only basic-auth usernames.

`PUT /api/settings/defaults` validates the headers, rate limit and the new-app limits (memory, CPU, processes),
then `Engine.ApplyDefaults` writes `00-global.yml` with a verify router (`Host(global.dermaga.internal)` + token on
the internal `:8099` entrypoint, service `noop@internal`, which answers 418 with the token), waits for the token,
writes the file without it and only then saves the `defaults` setting; if Traefik never answers, the previous file
is written back and Traefik's error returned (502). One verified write reaches every app that uses the defaults;
apps with their own values do not change. The domain watcher runs `SyncGlobal` before the app routes every minute,
so an upgrade first brings `00-global.yml` up to date and only then rewrites app routes that reference its names. Routes the startup reconciler writes before that (crash recovery, missing files) get the built-in value inline for every `default-*` name the current `00-global.yml` lacks (`reconciler.inlineMissingDefaults`).
New apps take memory, CPU and process limits from the defaults.

### 5.9 Updating dermaga (`UPD-1`–`UPD-4`, `SEC-22`, `REL-11`)

1. **Check** (`UPD-1`, `NFR-8`): Settings → Updates calls `POST /api/updates/check` only when the user clicks.
   `update.Source.Latest` reads `https://api.github.com/repos/r3p-dev/dermaga/releases`. A server running a
   pre-release is offered pre-releases too; a stable server only stable releases; drafts never (DEC-48). The tab shows
   the version, the release notes (the version's `CHANGELOG.md` section, which `make release` puts into the GitHub
   release) and their "Upgrade" section, which says whether Traefik restarts. A failed check degrades only this tab
   (502 with the reason, `NFR-4`).
2. **Start** (`POST /api/updates/apply` with the tag the check found): refused with 409 and the reason while a
   deployment is queued or building, or any app's release, rollback or route change holds its lock
   (`deploy.Engine.Busy`), at >= 95 % disk (`DISK-3`), or while an update job runs.
3. **Download and verify** (`SEC-22`): the daemon downloads `dermaga-linux-<arch>` and `checksums.txt` from the same
   release and keeps the binary only if its SHA-256 matches its line; otherwise nothing is written, the tab shows the
   refusal and the audit log has `update_refused`. The verified binary is written to `~/.local/bin/dermaga.new`.
4. **Hand over**: the daemon starts the job with `systemd-run --user --unit=dermaga-update.service --collect --
   ~/.local/bin/dermaga update apply --binary … --sha256 … --from … --to …` (outside `dermaga.service`, whose
   restart ends every process in its cgroup; DEC-47). The job re-checks the SHA-256, keeps the running binary as
   `dermaga.previous`, renames the new one into place and restarts `dermaga.service`. Apps and Traefik are separate
   units and keep serving (`REL-11`).
5. **Migrations**: the new daemon's `store.Open` copies the database to `dermaga.db.before-<new version>` before it
   applies a pending migration and refuses to migrate without a checked copy.
6. **Proof** (`UPD-3`): the job waits up to 60 s for `GET /api/health` (public, returns only the version) to report the
   new version (a 404 is a failure here; only `dermaga update rollback` accepts it, and only for a target whose
   `dermaga version` is older than `v0.10.0-rc.1`, the first with `/api/health`), then 15 s more without systemd restarting the unit. Otherwise it stops the unit, puts
   `dermaga.previous` back, restores `dermaga.db.before-<new version>` if the new version migrated (only when the
   database's schema is newer than the copy's), starts the unit and proves the old version answers.
7. **Result**: the job writes `update-result.json`; the daemon (new or restored) records it as
   `update_updated`/`update_restored`/`update_restore_failed` in the audit log and shows it as "Last update". While
   the job runs, the tab shows "restarting" and reconnects by itself.
8. **Installer** (`UPD-4`): when the installed dermaga runs and has `update apply`, `install.sh` verifies the
   binary as before, stages it as `dermaga.new` and runs that command itself; older versions are replaced and restarted
   as before. **Manual** (SETUP §6.3): replacing the binary and restarting still works; the migration backup is taken
   the same way. **Going back**: `dermaga update rollback` swaps `dermaga.previous` in and restores the backup the
   current version took, if any (the older binary refuses a newer schema).

### 5.10 Moving from vps-setup.sh (`MIG-1`–`MIG-3`, DEC-49)

The guide is `docs/MIGRATING-FROM-VPS-SETUP.md`. dermaga's parts:

1. **Alongside**: the installer runs over vps-setup.sh; its `/etc` files sit next to vps-setup's (the guide removes
   the old ones). The reconciler finds vps-setup's `traefik.container`, sockets and `web.network` without a marker,
   leaves them alone and does not start its own Traefik; the startup log and `doctor` ("traefik owner") name them,
   and the daemon pulls dermaga's pinned Traefik image in the background.
2. **Bridge**: `dermaga migrate bridge` writes `vps-setup-bridge.yml` into dermaga's dynamic folder from the Traefik
   labels of the running containers (`podman ps --filter label=traefik.enable=true`, vps-setup's own `traefik`
   excluded): routers, services (`http://<container>:<port>` on network `web`) and middlewares, names prefixed
   `vps-bridge-`, every router at priority 1. vps-setup applied its `secure` chain on the entrypoint; the bridge
   adds `secure@file` per router, after a router's own headers middleware (so its headers win over the default
   `Permissions-Policy`) and before anything else (redirects).
3. **Cutover**: the operator moves vps-setup's four Traefik units aside and restarts dermaga; the reconciler writes
   its own and Traefik restarts once (127 ms on `dermaga-vm`). `acme.json` is copied from the `traefik-acme` volume
   first, so certificates are reused.
4. **Apps move one at a time**: an app created in dermaga for the same domain is proven through the verify router
   and then outranks the bridge router; `vps remove` and another `dermaga migrate bridge` drop the old one, and the
   file goes when no labelled container is left.
   Going back for one app is deleting it in dermaga before its `vps remove` (route first, then the drain).
   Rehearsal: interruption per app is the cutover's Traefik restart only (about 0.14 s); see the guide's table.

### 5.11 Databases (`DB-1`–`DB-9`, DEC-56)

```mermaid
sequenceDiagram
    participant UI as Panel
    participant E as deploy.Engine
    participant R as Registry (HTTPS)
    participant H as Host (systemd, Podman)

    UI->>E: POST /api/databases
    E->>R: image configuration: architecture, PG_MAJOR, PGDATA (pinned digest)
    E->>E: store row, volume row, sealed credentials; take the database's lock
    E-->>UI: 202, then the page polls (operation, last_error)
    E->>H: pull by digest, podman secret create --env, volume unit, env file
    E->>H: dry-run, write unit, daemon-reload, start
    E->>H: pg_isready over TCP until it answers (2 min)
```

1. **Background work**: create, start, stop, restart, image update and delete answer 202 and run under the database's
   lock (`internal/deploy/database.go`); the panel's requests end after 15 s. Only requests that ask a registry may take
   longer: 45 s for the registry, 60 s to answer (`registryContext`), and a dump (4). The outcome is audited; a failure is kept
   in `last_error`. A database whose first start fails is stopped, so systemd does not retry it at every boot.
2. **New digest** (`DB-8`): check only shows it; apply resolves the tag again and needs the same digest. The new image is
   pulled first, then the unit is rewritten and restarted. The row gets the new digest only when the database answers;
   otherwise the unit goes back to the old digest. After a crash in between, the reconciler sees a unit with another
   image than the row and restarts it on the row's. The image that lost is removed if no app or database uses it: pulled
   by digest, it is never dangling, so no prune would ever take it.
3. **Links** (`DB-6`): a deploy merges the linked database's variables under the app's own and stores the result as that
   release's env version. Build arguments never contain them. Build, runtime and crash logs mask the password and URL of
   the release that printed them, not host, port, user and database name.
4. **Dump** (`DB-7`): `POST /api/databases/{id}/dump` runs `podman exec db-<name> pg_dump` and copies its output to the
   response. Headers go out with the first byte, so an early failure is a JSON error; a later one cuts the connection.
   After an abort the dump's server session is ended (`application_name = dermaga_dump`). The panel posts a form into a
   hidden frame, so the browser writes the file to disk as it arrives.
5. **Startup** (`DEP-10`): missing units, env files and secrets are restored from the row; a unit with other limits is
   rewritten without a restart; databases that should run are started before the apps, without waiting. A database unit
   without a row is reported and never removed, like its volume.

### 5.12 Uploads, Download volume, Restore dump and jobs (`VOL-9`, `VOL-10`, `DB-10`, `JOB-1`–`JOB-7`)

1. **Upload** (`VOL-9`): `POST /api/uploads` stores the upload (name, size, modification time, options) and an empty
   0600 file under `uploads/`; the same file resumes the target's active upload, another one is refused (one per volume,
   one restore per database: a partial unique index). Each part is `PUT /api/uploads/{id}/parts?offset=N` with the raw
   bytes (`application/octet-stream`, Origin checked), at most 10 MiB (the body limit of this path, `SEC-15`) and its
   SHA-256 in `X-Part-SHA256`; it is written at the offset, synced, and only then counted, so `received` never exceeds
   the bytes on disk. A part at another offset answers 409 with where to continue. The **DISK reserve** is 5 % of the
   file system (new builds stop at 95 %): the upload, every part, the unpacking and the pre-restore dump must leave it free.
2. **Unpacking**: `POST .../complete` takes the app's lock (`LockUpload`: no deploy, deletion or detach meanwhile) and runs
   `podman unshare dermaga volume-extract` on the volume's mount point. Inside Podman's user namespace the volume's files
   belong to their container user; `os.Root` keeps every path inside the volume, also through symlinks already there. The
   archive is read twice: first every entry is checked (absolute, `..`, a symlink out of the target folder, a hard link to
   anything but a file earlier in the archive, devices, FIFOs, sockets), and one refusal means nothing is written; then
   each file is written as `.dg-upload-<name>` and renamed into place, with set-user-ID and set-group-ID cleared and the
   owner of the volume's top folder. Free space is checked before each file and every 8 MiB. **Restart after upload**
   restarts the live release once, after the lock is released. Unpacking cannot be cancelled once it started.
3. **Download volume** (`VOL-10`): `POST /api/apps/{id}/volumes/{volumeId}/download` (a form, like a dump) streams
   `podman unshare tar --numeric-owner -czf - -C <mount point> .`; tar's exit code 1 (a file changed while it was read)
   still completes, anything else cuts the connection. One download per volume; only volumes attached to the app.
4. **Restore dump** (`DB-10`): `complete` on a restore upload takes the database's lock (`LockDBRestore`), dumps the
   current data to `pre-restore/<id>.dump.tmp` (0600) and renames it over the last one only when it is complete, then runs
   `podman exec -i db-<name> pg_restore --no-owner --single-transaction` (`--clean --if-exists`, `-n <schema>`) or
   `psql -X -q -v ON_ERROR_STOP=1 --single-transaction` for `.sql` and `.sql.gz` (unpacked by dermaga on the way), with
   the file on standard input; the password stays in the container (local socket). 60 minutes at most; **Cancel** and the
   time limit send SIGTERM, so the transaction is not committed. The output's last 64 KiB are kept with the password masked.
5. **Jobs** (`JOB-1`–`JOB-7`): a schedule is a systemd calendar expression (the panel's presets are such expressions) or
   `manual`. `systemd-analyze calendar --iterations=5` must accept it, and its next elapses must be a minute or more apart.
   A scheduled job gets `dg-job-<id>.timer` (`Persistent=true`: a run missed while the server was off runs once after
   it starts) and a oneshot service that runs `dermaga job run <id>`, which asks the daemon over `daemon.sock`. The run is
   `podman exec app-<name>-r<N> <args>` (the container's user and runtime environment, no shell). It is skipped, with the
   reason, while the previous run goes, while the app's lock is held (a deploy) or without a running live container;
   **Run now** is refused in those cases instead. The time limit sends SIGTERM, then SIGKILL after 10 s. Known limits: a
   command that ignores SIGTERM keeps running in the container after the client is killed; a timer that fires while the
   daemon is not running loses that run (the service fails in the journal).

## 6. State machines

All state transitions are explicit, strictly validated, and modified in exactly one place per domain.

### 6.1 Deployment Status (`DEP-9`)

Internal SQLite status values (`0001_init.sql`, `rolled_back` since `0005`) map to the PRD `DEP-9` UI labels via `store.DeploymentStatusLabel`: `probing` → `healthy`, `active` → `live`, `superseded` → `replaced by a newer deploy`, `switching` → `Switching traffic`, `inactive` → `Previous release`, `rolled_back` → `Rolled back` (owner wording, 2026-11-26); `queued`, `building`, `starting`, `failed`, `cancelled` map 1:1.
| State | Event / Trigger | Next State | Action / Side Effect |
|---|---|---|---|
| `queued` | Build worker picks the deployment | `building` | One build at a time server-wide (`DEP-5`) |
| `queued` | Newer trigger arrives for same app | `superseded` | Replaced in queue by latest commit (`DEP-5`); live release untouched |
| `building` | Git fetch fails / auth error | `failed` | Fetch uses a repo-scoped installation token via `GIT_CONFIG_*`; token masked in logs |
| `building` | Run `podman build` | `starting` | Enforces resource limits; streams logs with SEC-9 masking |
| `building` | Build fails / timeout (default 20 min, `DEP-7`) | `failed` | Prunes build context; records failure log |
| `starting` | Quadlet dry-run & start unit | `probing` | Generates Quadlet file with `DefaultDependencies=false` |
| `starting` | Dry-run fails / startup crash | `failed` | Removes Quadlet file; stops service |
| `building`/`starting` | `MemAvailable` < the release's memory limit | `failed` | Reason names both values; live release untouched (DEC-35) |
| `probing` | Healthy, no live release yet (first deploy) | `active` | Route written for this release (`DEP-3`) |
| `probing` | Healthy, a live release exists | `switching` | Starts the verified switch (§5.4 step 5) |
| `probing` | Probe fails / app health start timeout (`APP-5`) | `failed` | Stops candidate container; retains previous release |
| `switching` | Token B seen through Traefik | `active` | `FinishSwitch`; old release drained 10 s and stopped |
| `switching` | A verify step times out (30 s) | `failed` | Live-only route written back; candidate removed (`DEP-2`) |
| `switching` | Daemon stops mid-switch | `active` or `failed` | Restart recovery (§5.6): `active` if the route file already sends traffic to it |
| `active` | Replaced by a newer deploy | `inactive` | Image kept while among the last 5 previous releases |
| `active` | Replaced by a rollback | `rolled_back` | Same retention as `inactive` |
| (new row) | Operator rolls back to a retained release | `starting` | `trigger=rollback`; no build; refused while the app builds |
| `queued`/`building` | Operator clicks "Cancel" | `cancelled` | Terminates process group; cleans build context (`DEP-6`) |

**Steps** (`DEP-10`): `deployments.steps` holds the planned steps of a version (`code`, `build` for GitHub apps, `prepare` with a release command, `test`, `live`, `tidy`) with their start and end, and the current try of the health check. `GET /api/deployments/{id}` and the app's detail give each a state: `waiting`, `running`, `done`, `stopped` or `not_reached`. Versions from before 0020 that went live show every step as done, without times.

**Health check times** (`APP-5`): `health_interval_sec` is the wait between two tries and `health_try_timeout_sec` how long one may take; `health_timeout_sec` stays the total. An app from before 0020 has 0 for both and keeps the built-in values. Both are 1 to 300 seconds.

**Log lines** (`LOG-2`): `LogHub.Append` puts an RFC 3339 time before every line it stores and streams, after masking. `builder.StripLogTimes` takes it off where the text of a line is compared.

**Lists** (`UI-9`): `GET /api/deployments` takes `project`, `result` (`online`, `failed`, `skipped`), `period` (`7d`, `30d`, `all`) and `q`; `GET /api/apps/{id}/deployments` takes `result`. Filtering is in SQL and `total` counts the filtered rows. The first list also has the pushes that deployed nothing (`push_ignored` in Activity, status `skipped`), with the branch that was pushed.

### 6.2 App Runtime Status (`RUN-1`–`RUN-4`)
Derived from the live release's systemd user unit (`internal/deploy/runtime.go`): `running`, `starting`, `restarting`, `crash_loop`, `stopped`. During a crash loop the API also says whether systemd gave up (`gave_up`: `Result=start-limit-hit`) and how many crashes happened in how many seconds (`crashes`, `crash_window_sec`), counted from systemd's "Failed with result" journal entries, so a daemon restart does not reset them.

**Stop and start** (`RUN-4`): `apps.desired_state` is the owner's wish. `POST /api/apps/{id}/stop` stores `stopped`, stops the service and removes the unit and env file, so nothing on the server can start it: not a reboot, not the reconciler, not a pull that finishes late. The route file stays, so Traefik answers with its error page; route changes meanwhile are written without the proof, because no container can answer it. Every other way to start a container (deploy, rollback, fresh copy, restart) returns 409. `POST /api/apps/{id}/start` renders the same release again and starts it.

| State | Event / Trigger | Next State | Action / Side Effect |
|---|---|---|---|
| `stopped` | No live release, or unit inactive/failed | `starting` | Live release unit activating (`ActiveState=activating`) |
| `starting` | Unit becomes active (`SubState=running`) | `running` | Live release serving; CPU/RAM read via `podman stats` (5 s cache) |
| `running` | Operator clicks **Restart** (`RUN-3`) | `restarting` | `systemctl --user restart`; recorded in Activity (`AUD-1`) |
| `running` | Unit enters `SubState=auto-restart` (< 3 restarts in 5 min) | `restarting` | Systemd restarts with backoff |
| `restarting` | $\ge 3$ restarts in 5 min, `start-limit-hit`, or repeating `auto-restart` | `crash_loop` | Surfaces last 15 `journalctl` lines + Dashboard warning (`RUN-2`, `DASH-3`) |
| `crash_loop` | New release deployed or unit recovers | `running` | Crash-loop window resets on new release |

### 6.2a Database State (`DB-9`)
`databases.desired_state` is what the owner wants; the live state comes from the unit as in §6.2. The work in progress
(`operation`) lives in memory with the lock: a restart of the daemon drops it and the reconciler continues from the row.

| State | Event / Trigger | Next State | Action / Side Effect |
|---|---|---|---|
| (new) | Create | `running` | Pull, secret, units, start, wait until it answers |
| `running` | First start fails | `stopped` | `last_error`; Start tries again |
| `running` | Stop | `stopped` | Unit without `[Install]`, then `systemctl stop` |
| `stopped` | Start or Restart | `running` | As create, without a new password |
| `running` | Image update | `running` | New digest, or back on the old one with `last_error` |
| any | Delete (no linked app) | (removed) | Stop, remove unit, env file and secret, then the row; volume only if asked |

### 6.3 Onboarding State (removed, DEC-54)
There is no onboarding state machine any more: setup mode went in M12a (DEC-52) and the `setup_state` setting
with its states in M12b. What remains are plain facts: an admin password exists (`panel.sock` answers), a panel
domain is set (`01-panel.yml`), GitHub is connected (`github_app_id`). Old `setup_state` and `setup_token_*`
rows stay in `settings` unread (no migration, DEC-54).

### 6.4 Update Status (`UPD-2`–`UPD-3`)

The daemon's side changes only in `update.Manager.move` (`internal/update/manager.go`); every transition is tested
(`TestTransitionsUPD2`). The job's outcome is written to `update-result.json` and recorded by the next daemon.

| State | Event / Trigger | Next State | Action / Side Effect |
|---|---|---|---|
| `idle` / `failed` | "Check for updates" | `checking` | Reads the release list (only now, `NFR-8`) |
| `checking` | List read | `idle` | Newest release above the running version (or none) shown with its notes |
| `checking` | Release page unreachable or invalid | `failed` | Reason shown; nothing else degrades (`NFR-4`) |
| `idle` / `failed` | "Update" (not busy, disk < 95 %, no job running) | `downloading` | Binary and `checksums.txt` downloaded |
| `downloading` | SHA-256 mismatch or no checksum line | `failed` | Nothing written; `update_refused` in the audit log (`SEC-22`) |
| `downloading` | Verified, still not busy | `restarting` | `dermaga.new` written; `update_started`; job started with `systemd-run` |
| `downloading` | A deployment started meanwhile, or a write failed | `failed` | `dermaga.new` removed |
| `restarting` | `systemd-run` failed | `failed` | `dermaga.new` removed |
| job | New version answers within 60 s and keeps running 15 s | (new daemon) `idle` | `update_updated` |
| job | New version does not answer, or systemd restarts it | (old daemon) `idle` | Previous binary and, if it migrated, the database backup restored; `update_restored` (`UPD-3`) |
| job | The restored version does not answer either | — | `update_restore_failed`; the panel names `dermaga update rollback` and `journalctl --user -u dermaga` |

### 6.5 Lockout guard (`LOCK-1`–`LOCK-5`)
| State | Event / Trigger | Next State | Action / Side Effect |
|---|---|---|---|
| `none` | Access already in its final form (re-run) | `closed` | Final files re-applied; identical, so nothing reloads |
| `none` | Otherwise | `open` | Drop-in `00-dermaga.conf`: old ports + new port, `Match LocalPort <new>` → `AllowUsers server`, `AuthenticationMethods publickey`; `sshd -t`, reload, check sshd listens on exactly those ports; on any failure the previous file is restored |
| `open` | sshd logs `Connection from C port CP on S port <new>` and `Accepted publickey for server from C port CP` | `closed` | Final drop-in (port, keys only, `AllowUsers server`, no root), nftables and fail2ban with the new port only |
| `open` | User types `yes` (manual fallback) | `closed` | Same as above |
| `open` | 10 minutes, Ctrl+C, closed window | (exit) | Nothing closed; old access still works; re-running resumes |

---

## 7. Decisions log

Every architectural decision and workaround adopted during spikes and design is cataloged below with direct links to verified empirical findings.

| # | Date | Decision | Reason | Alternatives Considered | Evidence Link |
|---|---|---|---|---|---|
| **DEC-01** | 2026-11-15 | Traefik file provider with JSON-in-`.yml` | Eliminates container access to `podman.sock` (`SEC-5`). Reload latency ~301 ms. One invalid file freezes updates without crashing Traefik. | Docker provider (rejected: requires exposing `podman.sock` to container); Traefik HTTP API (rejected: adds stateful API surface). | [EVIDENCE.md §6](evidence/M0/EVIDENCE.md#6-spike-33-traefik-file-provider-atomic-rename-error-handling-and-verify-router) |
| **DEC-02** | 2026-11-15 | Hook relay container for Unix domain socket intake | Traefik cannot route directly to host Unix domain sockets. A minimal relay container forwards TCP to `$XDG_RUNTIME_DIR/dermaga/hooks.sock` without host port exposure (`SEC-3`). | Publishing host port (rejected: exposes unauthenticated TCP port); bind mounting socket into Traefik (rejected: Traefik lacks Unix socket backend support). | [EVIDENCE.md §4](evidence/M0/EVIDENCE.md#4-spike-31-hook-relay--host-loopback-isolation) |
| **DEC-03** | 2026-11-15 | Rootless network namespace probe for container health | Allows probing candidate containers by container name via `aardvark-dns` before public route cutover, without publishing ephemeral host ports (`DEP-1`). | Ephemeral host ports (rejected: port collisions, firewall complexity); Traefik internal routing (retained as second verification stage). | [EVIDENCE.md §5](evidence/M0/EVIDENCE.md#5-spike-32-http-probe-in-rootless-netns-via-aardvark-dns) |
| **DEC-04** | 2026-11-16 | HTTP/3 over systemd UDP datagram socket activation | Traefik v3.7 natively inherits UDP sockets when `FileDescriptorName=websecure` matches both stream and datagram definitions. Enables full HTTP/3 (QUIC) support (`HOST-6`). | Disabling HTTP/3 (rejected: loses performance benefits of modern HTTP/3 protocol); Traefik binding UDP directly (rejected: conflicts with socket activation). | [EVIDENCE.md §7](evidence/M0/EVIDENCE.md#7-spike-34-traefik-acme-with-socket-activation--http3-decision) |
| **DEC-05** | 2026-11-16 | Map Quadlet limits via `PodmanArgs=--memory=... --cpus=...` | Debian 13's Podman 5.4.2 rejects native Quadlet limit keys (`CPUs=`, `Memory=`). Mapping via `PodmanArgs=` limits container cgroup while keeping `conmon` unconstrained in system slice. | Systemd slice limits via `[Service] MemoryMax=` (rejected: cgroup OOM kills `conmon`, risking orphaned containers). | [EVIDENCE.md §8](evidence/M0/EVIDENCE.md#8-spike-35-quadlet-notifyhealthy-limits-dry-run-defaultdependencies-restart-backoff) |
| **DEC-06** | 2026-11-16 | `[Quadlet] DefaultDependencies=false` across all Quadlet units | Debian cloud images omit `network-online.target` from `multi-user.target`, causing Podman's wait-network service to hang 90 s at boot. `DefaultDependencies=false` drops boot delay from 91 s to 1.07 s. | Patching host systemd only (rejected: vulnerable to provider image variations); patching Quadlet under `[Unit]` (rejected: ignored by Quadlet generator). | [EVIDENCE.md §8](evidence/M0/EVIDENCE.md#8-spike-35-quadlet-notifyhealthy-limits-dry-run-defaultdependencies-restart-backoff) |
| **DEC-07** | 2026-11-16 | Build secrets (`--secret`) deferred to v1.1 | `--build-arg` leaks in image history layers via Buildah if followed by `RUN`. Supporting `--secret` requires dedicated UI, storage, and Containerfile changes. v1.0.0 uses `--build-arg` with warning in `APP-1` and SEC-9 log masking. | Forcing `--secret` into v1.0.0 (rejected: expands v1 scope and complicates simple single-Containerfile projects). | [EVIDENCE.md §9](evidence/M0/EVIDENCE.md#9-spike-36-podman-build-build-time-variables-secrets-and-log-masking) |
| **DEC-08** | 2026-11-16 | Pin SvelteKit 3 (`@sveltejs/kit@3.2.0`), Svelte 5, Tailwind v4 | SvelteKit 3 unifies configuration in `vite.config.ts`, adopts native `#lib` subpath imports, and Vite 8 / Rolldown builds in 381 ms under Bun 1.4+. Avoids building on deprecated SvelteKit 2 config. | SvelteKit 2 (rejected: uses deprecated `svelte.config.js` and custom `$lib` alias). | [EVIDENCE.md §13](evidence/M0/EVIDENCE.md#step-4-documentation-and-maintenance-review) |
| **DEC-09** | 2026-11-16 | Explicit calendar version `X-GitHub-Api-Version: 2026-03-10` | Guarantees deterministic REST API responses from GitHub across manifest conversions, installation tokens, and webhook configuration without relying on implicit fallback defaults. | Omitting version header (rejected: defaults to legacy 2022-11-28 behavior without forward API stability). | [EVIDENCE.md §13](evidence/M0/EVIDENCE.md#step-4-documentation-and-maintenance-review) |
| **DEC-10** | 2026-11-16 | Permanent host placeholder ISO for snapshot revert stability | Libvirt enforces that storage source paths recorded in snapshot metadata must exist on the host even for read-only CD-ROMs. Touch-created 0-byte placeholder prevents snapshot revert failure. | Editing snapshot XML directly (rejected: risk of corrupting saved VM memory state); deleting snapshots (rejected: loses verified baseline). | [EVIDENCE.md §1.1](evidence/M0/EVIDENCE.md#11-snapshot-revert-blocker--root-cause) |
| **DEC-11** | 2026-11-16 | Static UI dist generation via Makefile target sequencing | Go `//go:embed all:dist` in `internal/server/ui.go` requires `internal/server/dist` to exist during `go vet`, `go test`, `staticcheck`, and `govulncheck`. To ensure a fresh clone succeeds on `make check` without committing build output, `internal/server/dist` remains gitignored, and `Makefile` defines `ui` as a prerequisite for `lint`, `test`, `vulncheck`, and `build-all`. | Committing dist to git (rejected: commits build artifacts); checked-in dummy placeholder (rejected: risks packaging broken UI). | Finding 1 / Checkpoint M1-fix |
| **DEC-12** | 2026-11-16 | NFR-2 Idle RSS Budget (< 30 MB) and RFC 9106 Option 2 Argon2id Parameters | NFR-2 applies to idle RSS measured after a fresh restart (~12.8 MB idle). Argon2id verification temporarily consumes memory during hashing (RFC 9106 §4 Second Recommended Option: t=3, m=64 MiB, p=4; verification ~65 ms on VM). Transient peak memory allocation during password verification is accepted without invoking manual GC (`debug.FreeOSMemory`), as Go GC and the OS allocator return virtual memory pages over time, while keeping stored password hash parameters self-describing in the encoded string. | debug.FreeOSMemory() (rejected: owner opted for standard Go runtime behavior without manual GC hacks); reducing Argon2id memory below 64 MiB (rejected: weakens resistance against ASIC/GPU brute-force attacks). | Finding 5 & 6 / Checkpoint M1-fix2 |
| **DEC-13** | 2026-11-16 | Brand Identity Palette Derived from `ui/static/logo.svg` and WCAG AA Tokens | Visual tokens in `ui/src/app.css` strictly derive from the official Dermaga logo (`#1A1B36`, `#5B58A8`, `#7C78EE`, `#C9C5FB`). Light mode primary `#5B58A8` achieves 6.17:1 contrast on white. Dark mode primary `#7C78EE` achieves 4.81:1 on `#1c1917` (stone-900) and 10.71:1 with `#C9C5FB`. Focus ring `#7C78EE` achieves >= 3.63:1. High-contrast badge text `#4F4B9B` (darker shade of `#5B58A8`) ensures 6.79:1 on badge background. All 17 evaluated color pairings meet or exceed WCAG 2.1 Level AA. Multi-size favicons (16x16, 32x32, SVG) generated reproducibly via ImageMagick. | Arbitrary theme colors / default teal (rejected: violates brand consistency approved by owner); unadjusted logo periwinkle `#7C78EE` for light text (rejected: fails 4.5:1 AA contrast at 2.76:1 on white). | [EVIDENCE.md §6](evidence/M1/EVIDENCE.md#6-m1-brand-brand-identity-and-wcag-21-aa-contrast-verification) |
| **DEC-14** | 2026-11-16 | Tailwind v4 Class-Based Dark Variant (`@custom-variant dark`), Pre-Hydration Script, and Automated Axe WCAG AA Verification | Tailwind CSS v4 defaults `dark:` variants to `@media (prefers-color-scheme: dark)`. To support manual user toggle (`.dark` on `<html>`), `@custom-variant dark (&:where(.dark, .dark *));` is defined in `ui/src/app.css` alongside `color-scheme`. Flash of wrong theme is eliminated via synchronous inline `<head>` script reading `localStorage.theme` and falling back to OS preference. Contrast verification is upgraded from assumption-based scripts to automated `@axe-core/playwright` scanning of live rendered DOM in Playwright E2E and real VM deployment tests, asserting computed sRGB backgrounds (`rgb(12, 10, 9)` body, `rgb(28, 25, 23)` cards/surfaces) via canvas color conversion. | Assumption-based Python contrast script (rejected: failed to catch inactive dark mode utilities in v0.1.3); inline CSS media query overrides without `@custom-variant` (rejected: Tailwind v4 idiom requires custom variant directive). | [EVIDENCE.md §7](evidence/M1/EVIDENCE.md#7-m1-dark-class-based-dark-mode-and-live-dom-axe-aa-verification) |
| **DEC-15** | 2026-11-16 | Quadlet Unit Generator via Strict INI Serialization | Generates Quadlet `.container` and `.network` units with standard library INI writer. Enforces `[Quadlet] DefaultDependencies=false` across all units (DEC-06), maps cgroup memory/CPU limits via `PodmanArgs=` (DEC-05), configures exponential restart backoff in `[Service]`, drops all capabilities by default (`SEC-19`), and sets `Notify=healthy` when healthcheck is defined. Guards against systemd syntax injection: escapes `%` to `%%` in `HealthCmd` to prevent specifier expansion (`%h`, `%u`, `%20`), rejects trailing backslash (`\`) to prevent line continuation swallowing directives, and rejects newlines/null bytes across all fields. Validated on Debian 13 with `podman-system-generator --dryrun --user`. | External INI library (rejected: adds dependency); shell templating (rejected: risks command/argument injection). | [EVIDENCE.md §2](evidence/M2/EVIDENCE.md#2-quadlet-generator--dry-run-validation) |
| **DEC-16** | 2026-11-16 | Traefik Dynamic Switch Routing with Priority 10000 and Universal ACME | Dynamic app configs (`app-<name>.yml`) format typed JSON in `.yml`. Every router declares `tls.certResolver: le`. During blue-green deployments, switch rendering adds a temporary verify router (`app-<name>-verify`) with `priority: 10000`, `Header("X-Dermaga-Verify", "<token>")`, and upstream pointing to the candidate release service (`app-<name>-candidate`), enabling pre-switch verification without interrupting live traffic. | Separate verification entrypoint port on the host (rejected: exposes another port; since 0.7.0-rc.2 the verify router uses an internal entrypoint that is not published, DEC-33); verifying traffic directly against live router (rejected: risks serving broken candidate to public). | [EVIDENCE.md §3](evidence/M2/EVIDENCE.md#3-traefik-generator--switch-routing) |
| **DEC-17** | 2026-11-17 | Explicit Ownership Markers and Safe Startup Reconciliation (Empty-Database Protection) | Every Quadlet unit (`.container`, `.network`) and Traefik dynamic file (`.yml`) generated by Dermaga carries a machine-readable first-line comment marker (`# managed by dermaga; app=<name>`, `# managed by dermaga; network=<name>`, `# managed by dermaga; global`, `# managed by dermaga; static`). During DEP-10 startup reconciliation, files matching Dermaga's naming patterns without this marker are treated as foreign: reported, never touched or deleted. Per owner decision, when the database has 0 active apps while managed units exist on disk, orphan deletion is refused by safe default (Option A) to protect against unmounted, missing, or corrupt database paths; `dermaga reconcile --prune` overrides this safeguard when total cleanup is explicitly intended. Partial-database drift protection (Option C) is deferred and will be revisited together with automated backups in v1.1. | File naming prefix only (rejected: collisions with user units in shared `~/.config/containers/systemd`); unconditional pruning on empty DB / Option B (rejected: catastrophic data loss on DB misconfiguration); partial-database threshold protection / Option C (deferred to v1.1 alongside backups). | [EVIDENCE.md §4](evidence/M2/EVIDENCE.md#4-dep-10-startup-reconciliation-on-vm) |
| **DEC-18** | 2026-11-17 | Installer and binary split; Traefik written by the reconciler; binary at `~server/.local/bin/dermaga` | The Bash installer does only what needs root. Traefik's Quadlet unit, its two sockets and its static config are typed output of the Go generators (golden-tested, `SEC-18`), ensured by the startup reconciler like `web.network` and `00-global.yml`, so a deleted file or a reboot repairs itself (`NFR-3`) and a new release can pin a new image (owned files whose content is out of date are rewritten; unmarked files are foreign and Traefik is then not started). Unit names follow `HOST-6` with DEC-17 markers. The binary lives in `server`'s home because the panel must replace it as `server` (`UPD-2`); §5.1 previously said `/usr/local/bin`. | Bash heredocs for the Traefik units (rejected: a second, untested renderer); `/usr/local/bin` (rejected: not writable by `server`). | `internal/reconciler`, `internal/quadlet/traefik.go`, [M3 EVIDENCE](evidence/M3/EVIDENCE.md) |
| **DEC-19** | 2026-11-17 | Two-phase sshd lockout guard; new login detected from sshd's own log | Phase *open* adds the new port next to the old ones with a `Match LocalPort` block that admits only `server` with a key, ended by `Match all` so the lines after `Include` in Debian's `sshd_config` stay global (checked with the real `sshd -T`). Every sshd change is `sshd -t`-checked, reloaded, and verified by the listening ports; any failure restores the previous file. The new login is proven by the pair of lines sshd logs with `LogLevel VERBOSE` for one connection (`Connection from C port CP on S port <new>` and `Accepted publickey for server from C port CP`), whose format was copied from `dermaga-vm`. `ssh.socket` setups are refused. | Watching `ss`/`who` for a live session (rejected: misses short logins, does not prove key authentication); a timer that reverts (rejected: phase *open* never removes access, so there is nothing to revert). | `install/install.sh`, `install/testdata/journal_vm_verbose.txt` |
| **DEC-20** | 2026-11-17 | Traefik image pinned by tag and multi-arch index digest; directory mount; no ACME e-mail | `docker.io/library/traefik:v3.7.19@sha256:aa942a00…` is the OCI index digest from the registry (the M2 test pin `44b61e…` is the linux/amd64 manifest and would not pull on arm64). `~/.local/share/dermaga/traefik` is mounted at `/etc/traefik` (static file and `acme.json`, which Traefik rewrites in place), `dynamic/` read-only on top. No `AutoUpdate=registry` (vps-setup.sh has it): a digest pin cannot auto-update; new images ship with dermaga releases. Traefik's ACME `email` is optional (`omitempty` in its source), so the installer asks none; account behaviour without e-mail is verified with Pebble in M4. | A floating tag with auto-update (rejected: `SEC-20`); single-file bind mounts (rejected: atomic renames are invisible through them). | Registry query 2026-11-17: `$ HEAD /v2/library/traefik/manifests/v3.7.19 (Accept: OCI index, Docker manifest list)` → `content-type: application/vnd.oci.image.index.v1+json`, `docker-content-digest: sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf`; platform line `linux/amd64 sha256:44b61e76a251fe586d17d881fc900452d0a7b4a4b08c97ce6eac86d45b4c8b9d`. Traefik v3.7.19 source: `pkg/provider/acme/local_store.go` `172:				if err := os.WriteFile(s.filename, data, 0o600); err != nil {`; `provider.go` `452:	if p.account == nil \|\| len(p.account.Email) == 0 {`. Logs `traefik_image_query.log`, `traefik_acme_source_check.log`: removed 2026-11-17, see git history before this change; query also in `docs/DEPENDENCIES.md` §3 |
| **DEC-21** | 2026-11-17 | Laptop command: block first, then `Host *`; `IdentityFile` only for a matching key | ssh uses the first value it reads, so a block appended after a user's `Host *` could lose `User server`. The block is written first and followed by `Host *`, which keeps options at the top of the old file applying to every host exactly as before. The installer stores the login key's fingerprint; the command writes `IdentityFile` + `IdentitiesOnly yes` only for a `~/.ssh/*.pub` with that fingerprint (the open `LAP-1` item in `docs/PLAN.md`). The script contains no `'`, `\\` or `\'`, the only sequences fish interprets in single quotes; tested in sh (bash, dash), bash, zsh and fish. | Appending at the end (rejected: first-match precedence); always writing an `IdentityFile` (rejected: wrong file when keys differ). | `internal/access`. Container run 2026-11-17 (pinned Debian 13 CI image, command pasted twice per shell): `sh is: /usr/bin/dash`, `zsh 5.9 (x86_64-debian-linux-gnu)`, `=== zsh, existing unmarked Host dermaga, pasted twice` → `--- blocks: 1, backup: Host dermaga`, `=== sh, existing unmarked Host dermaga, pasted twice` → `--- blocks: 1, backup: Host dermaga`, `exit=0`. Log `lap1_dash_zsh_container.log`: removed 2026-11-17, see git history before this change |
| **DEC-22** | 2026-11-17 | Installer scope choices against vps-setup.sh | Same sysctl, fail2ban, sshd and nftables guarantees; nftables uses its own table `inet dermaga` and is never restarted. No `apt-get full-upgrade` (vps-setup.sh does one): re-runs must be a no-op (`INST-2`) and unattended-upgrades applies security updates daily. zram without the swapfile fallback. The provider's user is not deleted; with `AllowUsers server` it can no longer log in, and the summary says how to remove it. `doctor` in M3 runs the checks that exist so far (`INST-11`); `DOC-1` is completed in M9. | Copying vps-setup.sh's flow (rejected: no lockout guard, config file). | `install/install.sh` |
| **DEC-23** | 2026-11-17 | Owner decisions after the M3a review | (1) Sudo keeps a password by default (`HOST-7`, as vps-setup.sh); M3 scenario (a) is "only Enter at every choice, plus typing the sudo password when passwd asks for it". (2) Until `SETUP-1` exists (M4), the installer's summary points to `dermaga admin set-password`; M4 adds the first-run link and keeps the hint as the fallback. (3) `INST-10` is removed from v1.0.0: dermaga reaches GitHub only over HTTPS with the GitHub App, so pinning GitHub's SSH host keys protected nothing; the pinning code, its fixture and its tests were removed (PRD updated). (4) No ACME e-mail question; the Traefik account behaviour without an e-mail is checked with Pebble in M4 (DEC-20). (5) `golang.org/x/crypto` is updated before any VM scenario, so the binary tested in M3b is the one that ships. | — | `docs/PRD/install-and-access.md`, `docs/PLAN.md` M3/M4 |
| **DEC-24** | 2026-11-17 | Release files are assembled by `make release`, in CI on every push | The `v0.3.0-rc` release failed in a step that had never run before: it called `git` as root in a workspace owned by another user, and git refused ("dubious ownership"); only `server`'s git config had the `safe.directory` entry. `make release` (dist/: both binaries, `install.sh` stamped with the version, `checksums.txt`; refuses a dirty build and a tag that differs from `git describe`) now runs in the CI job after `make check`, as `server`, on every push; the release workflow runs the same command the same way and its root-only publish step calls no git (`GH_REPO`). `test/ci/simulate_release.sh` runs a release workflow's steps locally as GitHub does (root, `sh -e`, same image, workspace owned by uid 1001). | Adding `safe.directory` for root (rejected alone: the assembly would still first run on a tag). | `gh run view 43999148627`: `Build and publish \| Assemble release files \| failure`, `2026-11-17T01:57:54.5302152Z fatal: detected dubious ownership in repository at '/__w/dermaga/dermaga'`, `2026-11-17T01:57:54.5372790Z ##[error]Process completed with exit code 1.` `test/ci/simulate_release.sh` on the failed workflow: `::: step failed: Assemble release files`; on the fixed one: `::: all steps passed`. Logs `release_rc1_failure.log`, `release_sim_c7c4671.log`, `release_sim_fixed.log`: removed 2026-11-17, see git history before this change |
| **DEC-25** | 2026-11-17 | Owner decisions after the M3a fixes | (1) `prettier-plugin-svelte` 4.x, Go 1.27 and Bun 1.4.4 are upgraded later, as one separate change after M3 and before M4 (`docs/PLAN.md`). (2) `test/ci/` is a project directory for local rehearsals of CI and release jobs (`docs/CONVENTIONS.md` §3, edited with the owner's permission for that line only). | — | `docs/PLAN.md`, `docs/CONVENTIONS.md` |
| **DEC-26** | 2026-11-17 | Only EVIDENCE.md is committed per milestone; raw artifacts live in gitignored `tmp/evidence/` | The owner reviewed every existing screenshot and log; they made up ~2.1 MB of `docs/evidence/` (1.36 MB PNG, 0.72 MB logs) and are only needed while a milestone is under review. `docs/evidence/M<N>/` now holds only `EVIDENCE.md` with exact excerpts (≤ ~20 lines) and one line per screenshot citing its local `tmp/evidence/` path; `scripts/evidence-run`, Playwright (`EVIDENCE_MILESTONE`) and the VM scripts write to `tmp/evidence/<milestone>/`; `scripts/check-policy` and `scripts/check-commits` reject raw files under `docs/evidence/`. Old artifacts were deleted and stay in git history. | Keep committing logs and screenshots (rejected: repo size, review-only value); Git LFS (rejected: another tool and hosting quota for files nobody reopens); a separate evidence repository (rejected: two repos to keep in step). | `docs/evidence/README.md`, `docs/evidence/M3/EVIDENCE.md` (Process checkpoint) |
| **DEC-27** | 2026-11-17 | shellcheck is enforced in CI, optional locally | The owner's machine does not have `shellcheck`, and an unpinned container is not allowed. CI installs Debian trixie's `shellcheck` package in the pinned job container and runs `make shellcheck SHELLCHECK_REQUIRED=1` as its own step; locally `make check` runs it when installed and prints `SKIP shellcheck (not installed)` otherwise, never failing for the missing tool. | Run a shellcheck container locally (rejected: unpinned or extra container); require it locally (rejected: not installed on the owner's machine). | `.github/workflows/ci.yml`, `Makefile`, `docs/CONVENTIONS.md` §7.1 |
| **DEC-28** | 2026-11-17 | `test/vm/.shellcheckrc` disables SC2029 for the VM scripts only | The VM scenario scripts send about 50 `ssh dermaga-vm "…"` commands built from local variables (paths, names, ports defined in the script); expanding them on the client is the intent. shellcheck reads `.shellcheckrc` from the checked script's directory and its parents (shellcheck 0.10.0 manual), so the file applies to `test/vm/` only; every other finding is fixed or gets a targeted directive with a reason (`docs/CONVENTIONS.md` §7.1). | Per-line directives (rejected: about 50 identical lines of noise); quoting every remote variable (rejected: changes where expansion happens and risks breaking VM scripts that cannot run outside M3b). | `test/vm/.shellcheckrc`, `docs/evidence/M3/EVIDENCE.md` (Follow-up 2) |
| **DEC-29** | 2026-11-25 | Align GitHub App connection flow with PRD under Settings → GitHub | PRD (`GHA-1`) places **Connect GitHub** under **Settings → GitHub** rather than `/setup`, and M4 unlocked the panel at `admin_created` with an optional hook domain step. Moving the manifest callback to `/settings/github/callback` and installation callback to `/settings/github/install-callback` keeps `/setup` focused on admin/TOTP/hook-domain and blocks Connect GitHub until `hook_domain` is set (`SETUP-2`). | Keeping `/setup/github/callback` in `/setup` (rejected: contradicts PRD `GHA-1` and forces GitHub connection during initial setup). | `docs/PRD/apps.md` (`GHA-1`), `internal/server/github.go` |
| **DEC-30** | 2026-11-25 | `hook-relay` Quadlet uses `Rootfs=` on an empty directory with read-only `dermaga` binary | Eliminates any external base image or digest to maintain (`SEC-20`) because `dermaga` is a static `CGO_ENABLED=0` binary. Runs with `ReadOnly=true`, `NoNewPrivileges=true`, `DropCapability=ALL` (`CapEff=0`), `[Quadlet] DefaultDependencies=false` (`DEC-06`), `After=dermaga.service`, `Network=web.network`, and `hooks.sock` dir mounted read-only. | External `distroless` or `alpine/socat` image (rejected: adds external image dependency and digest churn). | `internal/quadlet/hook_relay.go`, `docs/DEPENDENCIES.md` §3 |
| **DEC-31** | 2026-11-25 | Pass git installation tokens via `GIT_CONFIG_*` and build-args via `--build-arg KEY` env | Keeps installation tokens (`GHA-5`) and build-arg values out of `/proc/*/cmdline`, `.git/config`, logs, and the database. On Linux, `/proc/<pid>/environ` is mode `0400` owned by `server`, readable only by the same UID (`server`) or `root`. | Passing `--build-arg K=V` on argv (rejected: exposes values in `/proc/*/cmdline`); git URL credentials (rejected: exposes token in `ps` and `.git/config`). | `internal/builder/builder.go`, [M6 EVIDENCE](evidence/M6/EVIDENCE.md) |
| **DEC-32** | 2026-11-26 | Immutable encrypted env versions referenced by each release (owner decision) | A rollback must restore the environment the release ran with, reproducibly, without putting secrets in release metadata. Every save of the runtime env stores a new `env_versions` row (AES-256-GCM, same binding as `apps.env_encrypted`, so version 1 reuses the existing ciphertext); `apps.env_version_id` is current, `deployments.env_version_id` is what the release ran with, and non-secret settings go to `deployments.runtime_config`. Versions a retained or in-flight release needs are never deleted. Build-time variables stay baked into the image (`DEC-07`, `DEC-31`). | One encrypted snapshot per deployment (M6: duplicates secrets per release and mixes them with plain settings); restoring the env at rollback time (rejected by the owner: not reproducible). | `internal/store/releases.go`, `0005_m7_releases.sql` |
| **DEC-33** | 2026-11-26 | Switch proof through Traefik with an echoed token, two steps | The verify router's first middleware returns its token in `X-Dermaga-Verify`, so a response with the token can only come from the file just written; the second token is written in the same file that moves the main router, proving that move is loaded before the old release is stopped. The verify router listens only on Traefik's internal plain-HTTP entrypoint `verify` (`:8099` inside the container, not socket-activated, never published on the host or opened in the firewall); `dermaga probe -host <primary> -verify-token <t>` reaches it from the rootless netns as `traefik:8099`, like the health probe (DEC-03). The upgrade applies it itself: the startup reconciler rewrites an outdated dermaga-owned `traefik.yml` and restarts Traefik once. Expected on every Traefik start: one warning "Unable to use socket activation for entrypoint" for `verify` (no systemd socket carries that name), after which Traefik binds `:8099` itself. | HTTPS to `127.0.0.1:443` with SNI = the primary domain (rc.1; rejected: with `sniStrict: true` Traefik refuses the TLS handshake for a domain whose certificate is still pending, so every switch failed until ACME finished, proven on `dermaga-vm`); fixed sleep after writing (no proof); comparing response bodies (apps differ); Traefik API (`DEC-01`). | `internal/deploy/switch.go`, `internal/traefik/render.go` |
| **DEC-34** | 2026-11-26 | App containers run with `RunInit=true` (owner decision) | Many apps run as PID 1 and ignore SIGTERM: on Debian 13's Podman 5.4.2 `podman stop` of `sleep` took 10.17 s (then SIGKILL) without init and 0.15 s with it; the dry-run turns `RunInit=true` into `--init` (catatonit 0.2.1, installed with Podman), and an unknown key fails the dry-run. Old releases now stop right after the drain. | Leave it to each app (slow stops for naive apps). | `tmp/evidence/M7/logs/runinit-vm.log`, `internal/quadlet/render.go` |
| **DEC-36** | 2026-11-27 | Secret values shorter than 4 characters are not masked in logs (owner decision; deviation from `SEC-9`'s "masked in build logs") | A 2-character value (`b2`) was masked inside an unrelated commit SHA on `dermaga-vm`, garbling the log without protecting anything: such short values occur everywhere. `builder.MinMaskedLength` = 4 characters (runes, not bytes); the env editor warns under a value of 1–3 characters that it is not masked in build and runtime logs. | Masking whole words only (secrets inside URLs and `KEY=value` would leak); masking every value (garbled logs, as observed). | `internal/builder/mask.go`, `ui/src/lib/components/EnvEditor.svelte` |
| **DEC-37** | 2026-11-27 | Push-to-deploy rules (owner decisions) | `DEP-5` as written, no automatic cancel. A push whose commit is already queued, in progress or live for the app is ignored: the delivery ID is outside the HMAC, so a captured signed body could otherwise be replayed under a new ID; Redeploy in the panel deploys the same commit again, and a force-push back to an older commit that is not live deploys. GitHub's Redeliver reuses the delivery ID ("If you request a redelivery, the `X-GitHub-Delivery` header will be the same as in the original delivery", docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks), so it is deduped too. A push that lists no files deploys (`APP-8`); so does one with 2048 commits ("The array includes a maximum of 2048 commits", docs.github.com/en/webhooks/webhook-events-and-payloads#push), since files of later commits are unknown. Ignored pushes are Activity entries with the plain reason, never deployment rows (`DEP-9` has no such status), and the newest shows in Settings → GitHub. Auto-deploy stays on after a manual rollback; the rollback dialog says "The next push to <branch> will deploy over this rollback." Live status: polling every 3 s while the tab is visible. | Cancel or coalesce the running build (contradicts `DEP-5`); a `skipped` deployment status (not in `DEP-9`); pausing auto-deploy after a rollback; a per-app SSE stream (a new pub/sub hub for little gain); a migration with a reason column on `webhook_deliveries` (Activity already holds it). | `internal/deploy/push.go`, `internal/webhook/webhook.go`, `ui/src/routes/apps/[id]/+page.svelte` |
| **DEC-35** | 2026-11-26 | Memory check, rollback refusal, retention, crash recovery | Owner decisions: refuse a deploy (before the build and before the start) when `MemAvailable` < the release's memory limit; refuse a rollback while the app builds. Retention keeps the live release plus the newest 5 earlier live releases (`DEP-4`), never removing an image a retained release shares. After a crash the route file decides which release is live (§5.6). The reconciler's re-rendered unit now matches the deployed one (it used `localhost/<name>:rN`, an image that never existed, and dropped limits and the env file). | Starting anyway when memory is short (risks OOM of the live release); cancelling the build for a rollback (the build would replace the rollback when it finishes). | `internal/deploy/switch.go`, `internal/reconciler/switch.go` |


| **DEC-38** | 2026-11-27 | **Accepted by the owner 2026-11-27.** DNS gate before a certificate is requested (`TLS-2`) | A domain can be saved with wrong DNS (warning), but it enters the route only after dermaga's DNS check has passed once (`domains.dns_verified_at`); from then on it is never taken out again, so a short DNS outage cannot drop a live site. Pending domains are rechecked every 5 minutes and by "Check again"; a pass re-applies the route safely (DEC-40). Existing domains are marked verified by migration `0006`, so the upgrade keeps them routed. Traefik retries every failed order on any dynamic config change (spike 2026-11-27), so a domain **without a certificate** whose order failed also leaves the route; it comes back on "Check again" or automatically at most once per hour (well under Let's Encrypt's 5 failed validations per hour), and the panel shows the next retry. Domains with an active certificate stay; a failed renewal is a TLS-4 warning (owner decision). Avoids Let's Encrypt's failed-validation limit for domains whose DNS is not ready. | Routing every domain at once (rejected: Traefik requests the certificate immediately and fails while DNS propagates); "Request certificate anyway" for proxied DNS (owner: not now, possible later option). | `docs/PLAN.md` M8 |
| **DEC-39** | 2026-11-27 | **Accepted by the owner 2026-11-27.** One router per host, one certificate per domain | A router with `Host(a) \|\| Host(b)` makes Traefik request one certificate for all its names, so one domain with wrong DNS fails the certificate of every domain of the app. One router per serving host and per redirect host gives each domain its own certificate and its own status (`TLS-3`). | One router with all hosts (current M2 rendering; rejected for the reason above). | `docs/PLAN.md` M8 |
| **DEC-40** | 2026-11-27 | **Accepted by the owner 2026-11-27.** One route builder; route edits applied with proof (`APP-10`) | `deploy.RouteSpecFor` builds the route (domains, headers, middleware) for the switch, the reconciler and panel edits; the two M7 copies passed no headers or middleware, so a deploy would have reset them. A route edit renders from the request, writes the file with a verify router (`app-<name>-verify`) to the live service, waits for the token through `:8099` (DEC-33), then writes the final file; only then is the database committed. On failure the previous file bytes are written back, the database is unchanged and Traefik's log line is shown. A crash in between leaves the old database, which the reconciler renders (§5.6). Edits while a release of the app is starting or switching get 409 (owner decision). The proof of a route change waits at most `DefaultRouteTimeout` (10 s; 8 s since rc.6, DEC-46), below the panel's 15 s HTTP write timeout (`SEC-15`); with the 30 s switch timeout the panel got no reply at all (found on `dermaga-vm` with 0.8.0-rc.1, fixed in rc.2). | Committing the database first and restoring it on failure (rejected: a crash leaves the new row with the old route). | `docs/PLAN.md` M8 |
| **DEC-41** | 2026-11-27 | **Accepted by the owner 2026-11-27.** Certificate status from `acme.json` and Traefik's log (`TLS-3`, `TLS-4`, `TLS-5`) | Active = the domain has a certificate in `acme.json` (expiry from its NotAfter); waiting for DNS = the DNS gate has not passed; requesting = DNS passed, no certificate and no error yet; failed = the newest ACME error for the domain in Traefik's JSON log (`journalctl --user -u traefik`), mapped from its ACME error type to plain words with what to do. TLS-4 warns when less than 1/6 of the certificate's lifetime is left (Traefik renews at 1/3), so the rule stays right for shorter Let's Encrypt lifetimes. | Traefik's API (rejected: DEC-01, no API surface); a fixed day threshold (rejected: wrong for 45-day certificates). | `docs/PLAN.md` M8 |
| **DEC-42** | 2026-11-27 | **Accepted by the owner 2026-11-27.** Header model: server defaults or the app's own list (`APP-3`, `APP-11`) | An app either uses the server defaults or has its own list (prefilled from the defaults; empty = all off), so a change to the defaults reaches only apps without overrides (M8 criterion). Every header is rendered as `customResponseHeaders` (empty value = removed from responses), which gives the same responses as today's `stsSeconds`/`contentTypeNosniff` while allowing each default to be removed or replaced. Defaults live in `settings` and are rendered in `00-global.yml`, referenced by apps as `…@file`; a defaults change is one verified write. Memory, CPU and pids defaults only prefill new apps. | Per-header diffs against the defaults (rejected: defaults would still change overridden apps); copying defaults into every app file (rejected: N writes and N verifications per change). | `docs/PLAN.md` M8 |
| **DEC-43** | 2026-11-27 | **Accepted by the owner 2026-11-27.** Middleware set and defaults (`APP-4`) | Exposed: compression (default on), rate limit (server default 100/s burst 200 as in `vps-setup.sh`, custom, or off), basic auth (bcrypt cost 5, hashed by the server; passwords of at least 12 characters, with a Generate button; owner decision after measuring 19 ms of Traefik CPU per request at cost 10 and 3.8 ms at cost 5 on the 2-vCPU VM), IP allowlist (IP/CIDR per line), max request body (Buffering, at most 32 MB: bodies over 1 MiB spill to Traefik's tmpfs, which counts against its 256 MiB memory limit; owner decision). Chain order: headers → allowlist → rate limit → basic auth → buffering → compress → strip prefix. Defaults apply to existing apps on upgrade, but rate limit and allowlist only if the spike proves Traefik sees the real client IP through socket activation (owner condition). | forwardAuth, circuit breaker, retry, CORS middleware (not in the PRD; CORS via custom headers). | `docs/PLAN.md` M8 |
| **DEC-44** | 2026-11-27 | **Accepted by the owner 2026-11-27.** Test DNS and ACME on `dermaga-vm` | `DERMAGA_DNS_RESOLVER` (an address) makes the DNS check use that resolver; it is set only by a test drop-in of the user unit, and `doctor` warns while it is set. **M11 (owner decision 2026-12-03):** `DERMAGA_ACME_CA` (an `https://` ACME directory) in the same drop-in makes dermaga render Traefik's `le` resolver with that CA and the root at `/etc/traefik/acme-ca.pem`, so `traefik.yml` keeps dermaga's marker and an image or static change reaches Traefik on `dermaga-vm` too; `doctor` warns ("acme ca"), `dermaga reconcile` from a shell reads it from `dermaga.service`. Before M11, `setup_pebble.sh` edited `traefik.yml` itself and dermaga treated Traefik as foreign. Pebble validates for real, using `pebble-challtestsrv` as its DNS, so correct DNS, wrong DNS and a failed challenge can each be shown; Pebble reaches the host's sockets through `host.containers.internal` (169.254.1.2, pasta `--map-guest-addr`); the VM's own IP is local inside the rootless netns and refuses (spike 2026-11-27), so `pebble-challtestsrv` A records for working test domains point there. The blocklist fallback was not needed; it is kept only as a third failure kind (rejected order). A new Pebble container forgets Traefik's ACME account and Traefik does not register again (`accountDoesNotExist`), so `setup_pebble.sh` drops the account from `acme.json` for each new Pebble container and restarts Traefik (test environment only; Let's Encrypt keeps accounts). Tests never use Let's Encrypt. | sslip.io (rejected: a real outside service); `PEBBLE_VA_ALWAYS_VALID` alone (rejected: a failure cannot be shown). | `docs/PLAN.md` M8 |
| **DEC-45** | 2026-12-01 | **Accepted by the owner 2026-12-01.** `00-global.yml` changes are proven like route changes; a default that is off stays defined (`APP-10`, `APP-11`) | `00-global.yml` gets a temporary router on the internal verify entrypoint with service `noop@internal` and the token as a response header (M8b spike: 418 with the token; a missing middleware disables the router, so a broken file is never proven). A default that is off (rate limit off, an empty header list) is rendered as an empty `chain`: app routes keep referencing the name, and Traefik refuses an empty `headers` middleware ("headers cannot be a standalone element", which stops the whole file). The watcher syncs `00-global.yml` before app routes; the startup reconciler, which writes routes before the watcher runs (crash recovery, missing route files), puts the built-in value into the route for any `default-*` name the current `00-global.yml` does not define, so no route ever references a missing name (rc.4, owner request). | Rewriting every app route when a default is turned off (rejected: N writes and N proofs, against DEC-42); proving the global file through an app's verify router (rejected: needs a live app, and fails on a server without one). | `docs/PLAN.md` M8, `tmp/evidence/M8/logs/spike-m8b-noop.log` |
| **DEC-46** | 2026-12-01 | The app lock records who holds it; a panel change waits briefly for the watcher (`APP-10`) | One lock per app serialises a release starting and switching, a rollback, a panel change (domains, headers, middleware, "Check again") and the domain watcher's own route proof; it now records which kind holds it. A panel change waits up to `PanelLockWait` (4 s) while the watcher holds it (a proof takes 2–3 s: Traefik applies file changes at most every 2 s, `providersThrottleDuration`, and the probe asks every second) and is refused at once with 409 naming any other holder ("A new release …", "A rollback …", "Another change to this app's route …", or, after the wait, "dermaga is updating this app's route by itself …"). 4 s wait + 8 s proof limit (`DefaultRouteTimeout`, was 10 s) + 2 s margin stay below the 15 s write timeout. The rc.5 VM run showed 2 s was too short (watcher proof 2.1 s: the refusal named the watcher correctly, but the change was refused); rc.6 waits 4 s. Found on `dermaga-vm` with 0.8.0-rc.4: "Check again" one second after the watcher started a proof got "a release is starting or switching" although none ran (finding 13; owner decision: fix before 0.8.0). | Waiting for any holder (rejected: a release can take minutes, far past the write timeout); a separate lock for route changes (rejected: a route change and a switch must never write the same file at once). | `docs/PLAN.md` M8 |
| **DEC-47** | 2026-12-02 | **Owner plan 2026-12-02.** The update job runs outside `dermaga.service`; the database backup is named after the version that migrates (`UPD-2`, `UPD-3`) | `systemctl restart dermaga.service` ends every process in the service's cgroup, so a child of the daemon cannot prove the new version or restore the old one; the panel starts the job in a transient user unit (`systemd-run --user --unit=dermaga-update.service`), the installer and `dermaga update rollback` run it in their own process. The job runs from the binary that is current at the start (renaming the file under a running process leaves it alone). Healthy = `GET /api/health` reports the new version within 60 s and `NRestarts` does not change during the next 15 s. Before a pending migration, `store.Open` writes `VACUUM INTO` a temporary file (it reads through the WAL; a file copy of the open database misses what is still in the WAL, shown by a test), checks it with `integrity_check`, renames it to `dermaga.db.before-<running version>` and keeps the newest 3; without a checked copy it does not migrate. A binary always migrates to its own newest schema when it opens the database, so the copy named after the version that migrated holds exactly the schema the binary before it used: restore and rollback need no other record of the previous binary, and restore only when the database's schema is newer than the copy's (a copy left by an earlier attempt at the same schema is never restored over newer data). `dermaga update rollback` reads the target's version with `dermaga version` before starting it; a 404 from `/api/health` counts as answering only for a version older than `v0.10.0-rc.1` (owner rule after the rc.1 run, where 0.9.0 was judged "did not start"). | A supervisor inside the daemon (rejected: killed by the restart); `OnFailure=` on the unit (rejected: cannot restore the database or report to the panel); a plain file copy of the database (rejected: owner, WAL). | `docs/PLAN.md` M10, `internal/update/job_test.go`, `internal/store/backup_test.go` |
| **DEC-48** | 2026-12-02 | **Owner plan 2026-12-02.** Release source, channel and trust (`UPD-1`, `SEC-22`, `NFR-8`) | The check reads GitHub's releases API for `r3p-dev/dermaga` only when the user clicks. A server running a pre-release is offered newer pre-releases and releases, a stable server only releases; drafts never. The binary is kept only if its SHA-256 matches the line in the same release's `checksums.txt`, fetched over HTTPS (redirects from https to http refused), like the installer: this proves the download is the published file, not that the release itself is trustworthy; signing is an M11 threat-model item (owner decision). `DERMAGA_RELEASES_URL` (https, or http to this machine only) points the check at a test source; it is set only by a drop-in on `dermaga-vm`, the daemon logs it at start and `doctor` warns while it is set (like DEC-44). Release notes are the version's `CHANGELOG.md` section, which `make release` extracts and a tag build refuses to release without. | Checking automatically (rejected: `NFR-8`); a channel setting (rejected: no requirement; the running version decides). | `docs/PLAN.md` M10 |
| **DEC-49** | 2026-12-03 | **Owner decision 2026-12-03 (M10b spike).** Moving from vps-setup.sh: cutover first, then apps (`MIG-1`) | Every dermaga deploy proves its route through dermaga's Traefik (`traefik:8099`, DEC-33), so no app can be deployed in dermaga while vps-setup's Traefik runs; PLAN's "recreate each app first, then switch Traefik" cannot work. Instead `dermaga migrate bridge` (Go, generic, no app knowledge) writes the old containers' labels as one file-provider file, the operator switches Traefik, and each app then moves into dermaga, where its route outranks the bridge's priority-1 routers. Label values stay strings and keys keep the labels' spelling (the file provider accepts both, `dermaga-vm`). `doctor` warns (not fails) about another tool's Traefik files, so the installer's health check passes alongside; the daemon pre-pulls dermaga's Traefik image so the cutover does not wait for it. | A Python script in the guide (rejected by the owner: the server should need nothing extra); recreating apps first (impossible, see above); copying vps-setup's labels into dermaga apps automatically (rejected: app-specific, and builds need the GitHub App anyway). | `internal/migrate`, [M10 EVIDENCE](evidence/M10/EVIDENCE.md) |
| **DEC-50** | 2026-12-03 | Traefik restarts: image pulled first; no static-config change for the restart gap (M11 spike) | A release with a new Traefik image (1.0.0: v3.7.19 → v3.7.20, three Traefik advisories) restarted Traefik before the image was on the server, so nothing answered while the new unit's `podman run` downloaded it (about 85 s on `dermaga-vm`, M10b spike). The reconciler now leaves Traefik running and the daemon pulls first, then restarts it (`TraefikRestartPending`, `PullAndRestartTraefik`), without delaying `/api/health` (the update job's 60 s window). The reconciler also treats Traefik as outdated when the running container's image is not the pinned one (owner review: a failed or interrupted pull left the unit current and the old image running unnoticed), and `doctor` warns ("traefik image") while it runs another image. The restart itself was measured on a throwaway socket-activated Traefik v3.7.20 (M11 spike, 50 req/s keep-alive plus a new connection every 20 ms): connections arriving while Traefik is down wait in the kernel queue that systemd keeps (delayed up to ~0.9 s, not lost); the failures (curl 35 `tls handshake eof`, a few default-certificate or `unrecognized name` answers) all fall in the ~70–130 ms after the new Traefik reports ready, before its first dynamic configuration (certificates, TLS options) is loaded; 3–5 failed new connections per restart. `providersThrottleDuration: 0s` and entry-point `lifeCycle` grace timeouts (`requestAcceptGraceTimeout` 2 s, `graceTimeOut` 10 s) did not change it. Owner rule: a change ships only at 0 failed requests, so none ships; every release that restarts Traefik keeps saying so with its measured impact (SETUP §6.3). | Static-config tuning (measured, no effect); a second Traefik sharing the sockets during the change (not tried; by reasoning it would only split the failures, since both accept on the same socket while the new one has no configuration); Traefik v3.8.0 (new minor, not for 1.0.0). | `internal/reconciler`, `cmd/dermaga`, [M11 EVIDENCE](evidence/M11/EVIDENCE.md) |
| **DEC-51** | 2026-12-03 | Panel request checks: exact `Origin`; one sign-in attempt per client at a time, at most two password hashes at once (audit 2026-12-03, rc.2) | `Origin` on a mutating request must equal `http://` + the request's `Host` (scheme, host and port): comparing the host name alone let a page on another `localhost` port (a developer's dev server) drive the panel, because browsers send the `SameSite=Strict` cookie across ports. The login rate limiter checked and recorded in separate steps, so parallel attempts all passed before the first failure counted, each holding argon2id's 64 MiB: `Begin` now reserves the client's single attempt and a parallel one waits for it to end (then sees its backoff); every argon2id run takes one of two slots, so memory stays at 128 MiB whatever the number of clients (clients are per source IP, and all panel traffic arrives from loopback through the SSH tunnel). Waiting rather than refusing keeps a double submit or parallel test workers from getting 429. | Rejecting parallel attempts with 429 (rejected: a double click fails and the e2e suite's parallel logins broke); a `Content-Type: application/json` check on mutating routes (audit suggestion; not needed once `Origin` is exact, M11b threat model). | `internal/server`, `internal/auth`, [M11 EVIDENCE](evidence/M11/EVIDENCE.md) |
| **DEC-52** | 2026-12-13 | **Owner decision 2026-12-13.** Direction change: Dokploy's feature set and UI structure; public panel; backups deferred; versioning back to 0.x | The first goal becomes umimaclean live on dermaga, built along the user's flow (A record → install → log in → Connect GitHub → project → services → deploy), with Dokploy's information architecture (projects → one hidden environment → services) as the model for layout and features only (no Dokploy code, assets or text; never its `proprietary` folder). The panel is public on its own domain through Traefik with Let's Encrypt from the first minute (`PNL-1`, `PNL-2`); the installer asks for that domain and checks its DNS before any change (`INST-13`) and sets one password for sudo and the panel (`INST-14`), so setup mode and the setup token go (`SETUP-1`–`SETUP-3` removed). GitHub webhooks move to the panel domain (`GHA-9`): the hook domain goes, while the relay container stays, pointed at a new `panel.sock`, because Traefik still cannot reach a host Unix socket or host loopback (DEC-02, DEC-30). Failed panel logins feed a fail2ban jail on 80/443 (`HOST-8`). Databases come before scheduled backups ("Download dump" first; the `summary.md` §7 backup sentence is rewritten when the database milestone starts). Compose stays rejected; a public image becomes a source. Migrations are append-only from now on. Versions go back to 0.x (option D): the six `v1.0.0-rc.*` GitHub releases become drafts (owner step), which the panel's update check skips (`release.go` skips drafts; GitHub lists drafts only to users with push access) and which `releases/latest` never returns. M11 is paused, not reverted; its REL run moves to the hardening milestone before any 1.0. | Tag the current state `v1.0.0` (rejected: the owner wants the new scope first); keep `v1.0.0-rc.N` (rejected: rc for months of features); `v2.0.0` pre-releases (rejected: a 2.0 with no 1.0); a TCP listener reachable by Traefik instead of the relay (rejected by the owner: widens what containers can reach). | `tmp/dokploy/PROPOSAL.md`, `tmp/dokploy/DOC-CHANGES.md` (not committed) |
| **DEC-53** | 2026-12-13 | M12a: how the public panel is served and guarded (`PNL-1`, `PNL-2`, `INST-13`, `INST-14`, `HOST-8`) | (1) `panel.sock` is always bound but its listener closes every accepted connection until an admin password exists (checked per connection, remembered once true), so the relay and Traefik get nothing, not even a 404. (2) The panel socket and loopback share one route table; a middleware on the socket checks `Host` (panel domain; `/hooks/github-app` also on the old hook domain until `GHA-9`), `Origin: https://<panel domain>`, and marks the request public: `__Host-dermaga_session` with `Secure`, client address from `X-Real-Ip` (unmapped `::ffff:`). Loopback keeps `dermaga_session` without `Secure` (plain HTTP through the tunnel) and the TCP peer. The webhook handler lost its own `hooks.sock`. (3) `01-panel.yml` is written by the domain watcher with proof through a verify router (like DEC-42's defaults); its CSP allows scripts from `'self'` plus the SHA-256 of every inline script in the embedded build, computed at start, so it always matches the binary; forms may post to `https://github.com` (manifest flow). Login gets its own router with a Traefik rate limit of 10 a minute per TCP peer, before the daemon's backoff. (4) Traefik does not order a certificate again after a failed order, even once the CA is reachable (spike 3); with no certificate and an order error since the last request, the watcher renames the panel routers (`panel-N`) every 15 minutes, four tries an hour under Let's Encrypt's five failed validations per hostname and hour. With `sniStrict` the panel refuses TLS until then; recovery is the tunnel (`LAP-1`). (5) Failed logins print one fixed line `dermaga: panel login failed from <ip>` to the journal for fail2ban (jail in M12b). (6) The installer downloads and verifies the release binary first and runs its `check-domain` (A/AAAA) before any change; a re-run reads `install-state` read-only (no migration) so it asks for no password that exists. (7) Minimum admin password length 12 everywhere (installer, recovery socket, CLI, Settings). | A TCP listener for Traefik (rejected by the owner, DEC-52); answering 503 before the password (rejected: still answers); a CSP with `'unsafe-inline'` scripts (rejected: not strict); SvelteKit's own CSP meta tag (rejected: unproven for the SPA fallback page); retrying the certificate hourly like app domains (rejected: the panel is the way in); trusting `X-Forwarded-For` (rejected: client-controlled). | `internal/server/panel.go`, `internal/traefik/panel.go`, `internal/deploy/panel.go`, `install/install.sh`, `docs/evidence/M12/EVIDENCE.md` |
| **DEC-54** | 2026-12-15 | M12b: the panel domain is never an app's; webhooks move to it; onboarding state goes (`PNL-1`, `GHA-9`, `APP-2`, `HOST-8`, `INST-13`) | (1) **No app on the panel domain.** Traefik matches `Host` exactly, so only the panel domain itself collides (a name under it is a different host; the panel router does not match it). It is refused everywhere a domain enters: the app domain form (UI, before saving), `PUT /api/apps/{id}/domains`, app creation, `POST /api/domains/check`, the route builder (`traefik.ValidateAppSpec` with `ReservedHost` → `ErrPanelDomain`), and in reverse Settings → Panel and the installer refuse a panel domain an app already serves. An existing app route that claims it (written before M12b, or by hand) is **taken out of Traefik** by the reconciler at start and by the domain watcher, listed in the startup summary (`routes_refused`) and Activity; that app is offline on that name until its domains are fixed. Refusing beats ordering by router priority: the panel must never depend on another router losing. (2) **Settings → Panel** (`GET/PUT /api/settings/panel`, `POST /api/settings/panel/check`) replaces Settings → Hook Domain. Saving: name syntax, not an app's, DNS A/AAAA check, then `Engine.SetPanelDomain` writes `01-panel.yml` with proof and clears `panel_cert_requested_at` for a new name, so the certificate retry starts over (old values restored if Traefik refuses), then `EnsureGitHubRelay` (a server without GitHub had no relay: found on dermaga-vm), then the webhook move. (3) **Webhook move order**: panel route proven → `PATCH /app/hook/config` with `https://<panel domain>/hooks/github-app` → only after GitHub accepts it the hook domain's route and setting go (`RemoveHookDomain`, audit `hook_domain_removed`). If GitHub refuses, the hook domain keeps serving and the save answers 502 "pushes still go to …; save again". A connect from the panel domain stores `github_webhook_url` and `github_app_origin`; when the App's origin is not the panel domain the GitHub tab shows the URLs to paste into the App's settings (homepage, callback, setup URL), dismissed per origin. Connect GitHub needs a panel domain and is started from it, because GitHub returns the browser to the manifest's address. (4) **Disconnect keeps the relay** while a panel domain exists (it carries the panel); M12a removed it and took the public panel down. (5) `setup_state` (`auth.SetupState`) and `SessionInfo.setup_state` are gone; the layout banner "Setup incomplete: hook domain" too. Old `setup_state`/`setup_token_*` rows are left unread: dropping them is one `DELETE`, but it would be the first schema/data migration since 1.0.0-rc.1 and would make going back to rc.6 need the database restore, for three dead rows. (6) The current-session lookup (Sessions, revoke others, GitHub state binding) reads the cookie by the request's name (`__Host-dermaga_session` on the panel domain); M12a read only `dermaga_session`, so on the panel domain "this session" was never found. (7) fail2ban jail `dermaga-panel` (`HOST-8`): `backend = systemd[journalflags=1]` (user journals; fail2ban 1.1.0 reads the flag only as a backend option, a separate `journalflags` key is ignored: v0.11.0-rc.1 shipped that and the jail saw no line, found on dermaga-vm with `fail2ban-client -d`), `journalmatch = _SYSTEMD_USER_UNIT=dermaga.service _UID=<server>`, `port = 80,443`, `protocol = tcp,udp` (nftables-multiport iterates protocols: `_nft_for_proto-multiport-iter`, read on the VM), 10 in 10 minutes, 1 hour, no increment; written before `recidive`. Its filter includes `common.conf` and matches `^%(__prefix_line)sdermaga: panel login failed from <ADDR>$` with `_daemon = dermaga`: the systemd backend hands the filter `<host> dermaga[<pid>]: <message>`, not the bare message (rc.1 anchored at the message and matched 0 of 39 journal lines). **Recidive counts only `sshd` bans** (owner decision 2026-12-15, `HOST-8` reworded): the stock filter counts every other jail's bans, so three panel bans would have closed SSH; the installer writes `filter.d/dermaga-recidive.conf`, which includes the stock `recidive.conf` and overrides `failregex` to `NOTICE\s+\[sshd\]\s+Ban`. (8) The installer refuses a panel domain an app already serves **before any change** (`dermaga install-state --domain`, read-only, prints `domain_owner=<app>`); `install-settings` keeps its own late refusal. (9) `write_file` gives folders it creates inside the server home to the server user (rc.1 left `~/.config/systemd/user/dermaga.service.d` owned by root, so the server user could not change its own drop-ins). | Priority-ordering the panel router above app routers (rejected: a misconfigured app router could still win on an equal rule); keeping the hook domain as an option (rejected, DEC-52); a migration that deletes the old rows (rejected for now, see (5)); stopping the relay on Disconnect and starting it again from Settings → Panel (rejected: the panel would go down with GitHub). | `internal/traefik/validate.go`, `internal/deploy/route.go`, `internal/deploy/panel.go`, `internal/reconciler/reconciler.go`, `internal/server/settings.go`, `internal/server/github.go`, `install/install.sh`, `docs/evidence/M12/EVIDENCE.md` |
| **DEC-55** | 2026-12-16 | Stdlib OCI Distribution v2 client for public image digest/config inspect (no new Go module) | `IMG-2` and `IMG-3` resolve multi-arch index digests and optional `EXPOSE` ports without pulling multi-hundred-MB images. A small `net/http` client (`HEAD`/`GET /v2/.../manifests/...`, Bearer `WWW-Authenticate` challenge scoped strictly to the issuing host, HTTPS-only with max 3 redirects, `http.MaxBytesReader` caps, `sha256:`-only digests) keeps the static binary minimal (`SEC-20`) and enforces every security rule directly. | Adding `google/go-containerregistry` or shelling out to `skopeo` (rejected: large dependency tree / extra host package not installed by `install.sh`). | `docs/DEPENDENCIES.md` §2 |
| **DEC-56** | 2026-12-17 | Managed databases (`DB-1`–`DB-9`): PostgreSQL first, password as a Podman secret file, dumps streamed from `pg_dump` | (1) **Scope** (owner, 2026-12-17): 0.15.0 ships PostgreSQL only; MariaDB and Valkey are M18. `databases.engine` is checked by a trigger, not a `CHECK`, so a later append-only migration replaces the trigger instead of rebuilding the table. A link stores its database's engine (composite foreign key), and `UNIQUE(app_id, engine)` gives one link per engine. (2) **Password delivery**: Quadlet `Secret=` mounts it under `/run/secrets`, read through `POSTGRES_PASSWORD_FILE`. `podman secret create --env` reads the value from dermaga's child environment, so it is in no argument list. The official entrypoint needs it only to initialise an empty volume. (3) **Health check over TCP loopback** (`pg_isready -h 127.0.0.1`), not the Unix socket: during first initialisation the official entrypoint runs a temporary server with `listen_addresses=''`, which answers on the socket and then shuts down, so a socket check reports ready too early. `pg_isready` sends no password. (4) **Dump**: `pg_dump -Fc --no-owner --no-acl` through `podman exec` over the local socket, which the official image trusts, so no password is passed. Standard output goes straight to the response; an error midway aborts the connection, so the browser reports a failed download. (5) **App environment**: a deploy of a linked app stores the merged environment as its own env version, so a rollback restores the database variables of that release with the existing mechanism (DEC-32). (6) **Digest refresh** keeps the old digest in the database row until the new container is healthy, so a crash midway comes back on the old one. (7) **Names** are at most 24 characters because `db-<name>-data` must pass the 32-character limit of `SEC-17`. (8) **Image checks** (M16a): the registry client (DEC-55) reads the image configuration before anything is stored and requires a build for the server's architecture, `PG_MAJOR`, and a `PGDATA` inside the data volume. A reference with tag and digest is asked for by its digest, so a built-in pin still works after its tag moved. (9) **One lock per database**, the same as an app's: a dump holds it too, so one dump runs at a time and nothing stops or deletes the database under it. (10) **Secret lifecycle**: created or replaced at every start, recreated by the reconciler when missing, removed on delete. (11) **Found on `dermaga-vm`** (M16b): an image pull may take 15 minutes, not 5 (180 MB took 6 min 43 s on a phone hotspot); pull errors are matched as whole words, because a layer digest that contains `403` was reported as a login error and stopped the retries; registry requests may outlast the panel's 15 s; unused database images are removed by digest. A stopped database's image needs no protecting tag: `podman image prune` takes only dangling images, and one pulled by digest is not. Walking the panel against the real daemon found more: the dump form was refused with 415 (the JSON-only rule now makes one exception, with the same `Origin` check); `podman ps --format {{.ImageID}}` fails on a container without an image (`hook-relay`) unless `--no-trunc` is set, so no image was ever removed; a volume's size is read with `podman unshare du`, because its files belong to another user ID; and a stored variable that cannot be read stops the save. The second VM run and the reboot found: an image cleanup that cannot check an image now warns (daemon log and health checks); a database unit may start for 960 s; a live image app whose image is missing is pulled by the daemon (DEC-57); a new database or app showed no project in the breadcrumb until a reload; deleting an image app now removes its image. (12) **Measured interruption**: a new digest 2.3 s at most (text: 2–5 s); an image app with a volume 5.7 s and 6.7 s (text: 5–10 s), which replaces M15's 0.38 s. | A `CHECK` on `engine` (rejected: SQLite cannot alter it without a rebuild); a 0600 host file mounted into the container (rejected: a host bind mount, `SEC-19`); `POSTGRES_PASSWORD` as a variable (rejected: shown by `podman inspect`); a separate PostGIS type (rejected: a custom image covers it); a network per project (deferred: the same trade-off as between apps today). | `docs/DEPENDENCIES.md` §3; [entrypoint](https://github.com/docker-library/postgres/blob/master/docker-entrypoint.sh); `docs/evidence/M16/EVIDENCE.md` |
| **DEC-57** | 2026-12-18 | A live image app whose image is missing at startup is pulled by the daemon, not by the startup reconciliation | Measured at a reboot on `dermaga-vm` (M16b): a unit whose image is missing pulls it when it starts, and Podman inside systemd extends the unit's start timeout while it pulls (`EXTEND_TIMEOUT_USEC`), so `TimeoutStartSec` does not cut the pull off (the image app's unit, with `TimeoutStartSec=30` from its health timeout, pulled for 212 s and started). The gain is elsewhere: the startup reconciliation's `systemctl start` of such a unit waited for the whole pull (about 3.5 minutes for `nginx-unprivileged` on a phone hotspot), and a unit's own pull has no 15-minute limit, no retries and no digest check. So the reconciler leaves such a unit stopped and reports it (`LiveImagesMissing`); the daemon pulls the image in the background under the pull limit with retries and the digest check (`deploy.Engine.PullAndStart`). A deploy or rollback of the app cancels that pull, and the unit starts only under the app's lock (DEC-46) while the release is still live and no deploy is queued or running, so it never runs beside a newer release or on its volume. `dermaga reconcile` only reports such units. A database's unit has no `Notify=healthy`, so its `TimeoutStartSec` is the pull limit plus a minute (960 s), which does not rely on Podman's extension. Known limit (owner, 2026-12-18, no change in 0.15.0): systemd also starts the app's unit at boot (`WantedBy=default.target`), so the image is downloaded twice at once, by the unit and by the daemon (206.6 s and 212.3 s); one container runs. | Raising the app unit's `TimeoutStartSec` to the pull limit (rejected: the engine's `systemctl start` blocks, and with `Notify=healthy` that limit is also the health deadline, so a deploy of an unhealthy app would hang 15 minutes before its self-heal); pulling in the foreground during the reconciliation (rejected: the panel would wait for it). | `docs/evidence/M16/EVIDENCE.md` |
| **DEC-58** | 2026-12-29 | A new database password reaches PostgreSQL and the connected apps, or neither | (1) The new and the old password are stored first, marked in the sealed credentials; then PostgreSQL gets the new one as a SCRAM verifier, never in plain text and never logged; then one transaction stores the credentials and the changed variables of every app version; then each connected app starts a fresh copy. (2) A failure before that transaction puts the old password back in PostgreSQL. After a stop of the daemon in between, the next start asks PostgreSQL which of the two works and finishes in that direction (`settlePassword`). (3) In the stored versions the new password replaces the old one inside values too, such as `DATABASE_URL`, so new passwords use only characters that need no escaping in a URL. When somebody typed the password into a variable of their own, the change is refused and names that variable. |
| **DEC-59** | 2026-12-29 | A database is reachable from outside only through an SSH tunnel | The switch publishes the port on `127.0.0.1` of the server (from 15432 up) and the panel shows the `ssh -L` command. Nothing listens on a public address and the firewall stays at 80 and 443 (`SEC-4`). Every local user of the server can then try the port, so it is off by default and the password still counts. |
| **DEC-60** | 2026-12-29 | "Your data is safe" is computed, not assumed | `internal/server/backup_safety.go`: safe only when the last run went well, reached a place outside this server and the next planned run is at most an hour late. Otherwise the panel names what is wrong: no backup, only on this server, turned off, late, or failed. |
| **DEC-61** | 2026-12-29 | The list of blocked addresses is computed from the audit log, not asked from fail2ban | fail2ban answers only root and dermaga runs without it. `firewallBlocks` replays the recorded wrong sign-ins with the numbers of the installer's jail (10 tries in 10 minutes, 1 hour); a test compares them with `install.sh`. "Unblock all" ends only the waits of the panel itself; for a firewall block the panel shows the `fail2ban-client` command. Limits: a ban lifted by hand still shows until its hour is over, and a changed jail is not seen. |
| **DEC-62** | 2026-12-29 | One table of sentences for Activity | `activityTexts` in `internal/server/activity.go` turns an event and its details into a title and a note. An event without a row, or with a missing value, shows its stored description; a test finds every recorded event in the code and wants a row for it. The CSV file has at most 10,000 rows, and a cell that starts with `=`, `+`, `-`, `@`, tab or return gets a `'` in front, so that a spreadsheet does not run it. |
| **DEC-63** | 2026-12-29 | A waiting restart is a check, not a notification | The event list in the `notifications` table is a `CHECK` constraint, and tables are never rebuilt. So the restart shows on Server and Home, and "Tell you when a restart is needed" turns that check on and off. Debian restarts the server by itself at 04:00. |
| **DEC-64** | 2026-12-29 | An app is in a crash loop after 3 restarts in 10 minutes | The window was 5 minutes, while the alert for a crash already looked at 10. One number now serves both, and it is what the panel says. |
| **DEC-65** | 2026-12-29 | Website pictures: the site's own `og:image`, fetched by the daemon | (1) `refreshPictures` looks every minute and fetches after a new version, and at most once a day; opening a page never does. (2) The start page is this server itself, so the request for exactly that host name goes to Traefik on `127.0.0.1:443`, without checking the certificate, which may not be there yet. The blocked ranges stay closed for every other name. (3) The picture's address is not trusted: the rules of the webhook sender (https only, the address checked at the moment of connecting), at most 3 redirects with the same checks, 20 s in all, 512 KiB of HTML, 5 MB and 9 million pixels. (4) JPEG, PNG and WebP by content. JPEG and PNG are made again at most 960 px wide; the standard library has no WebP, so that stays as it is. (5) A website in trouble (no answer in time, no connection, 5xx, or a start page that is not a 200) keeps the picture it had and is asked again after an hour. Only a website that answers and has no usable picture (`picture.ErrNone`) loses it, and shows the tile until the next daily try. `DERMAGA_TRAEFIK_HTTPS` replaces the address of Traefik in tests. |
| **DEC-66** | 2026-12-30 | Each project has its own network with `isolate=strict`; a running server moves without a restart | (1) Measured on `dermaga-vm` with Podman 5.4.2: a normal network and `isolate=true` both leave a project open to containers in `web`; only `strict` closes it. (2) The move is live (`podman network connect` and `disconnect`) and the unit file is written first, so a restart in the middle gives the same result. (3) Nothing leaves `web` before the update has succeeded and 10 minutes of open connections were looked at; a link to another project keeps both sides as they are, so no link is cut silently. A connection that is opened less often can be missed. (4) Measured in the upgrade from `v0.17.1`: no container restarted, each project left in under 2 s; a public app is out of `web` for about 0.1 s, in which a new request can get a 502, and a request that uses a database at that moment can fail once. (5) `apps.name` and `databases.name` keep their server-wide `UNIQUE`, because tables are never rebuilt; people see `shown_name`. (6) Measured with Podman 5.4.2 (aardvark-dns 1.14.0): a container in two networks gets the addresses of a name from both. A name that an old part still has in `web` is therefore refused in other projects, and a new part has no name in `web`; a unique alias alone would not help. | A restart of every container into its new network (rejected: seconds of downtime for each app and database); one step inside the update job (rejected: the update would take 10 minutes longer, and a failure would undo the version); keeping `web` for everything and relying on passwords (rejected: `NET-1`). |
