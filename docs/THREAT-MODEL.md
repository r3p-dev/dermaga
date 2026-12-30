# Threat Model (`dermaga` v1.0.0)

This document summarizes the assets, trust boundaries, threats, mitigations (`SEC-1`–`SEC-23`), and accepted risks for `dermaga` v1.0.0.

---

## 1. Assets

1. **Host & SSH access** (`server` user, SSH keys, sudo password, nftables, fail2ban).
2. **Master encryption key** (`~/.config/dermaga/master.key`, `0600`) and SQLite database (`dermaga.db`, `0600`).
3. **Secrets**: admin password hash (Argon2id), TOTP secret, GitHub App private key & webhook secret, per-app encrypted environment variables (`env_versions`), database credentials.
4. **Application data**: managed databases and named volumes, and the dumps downloaded from them.
5. **Control plane & traffic**: panel listeners (public `panel.sock` behind Traefik and the relay, recovery `127.0.0.1:7070`), daemon recovery Unix socket (`daemon.sock`), Traefik dynamic routes (including `01-panel.yml`), and ACME certificates (`acme.json`).

---

## 2. Trust Boundaries

1. **Public Internet → Traefik (`:80`, `:443` TCP/UDP)**:
   - Unauthenticated visitors reach app containers, the panel login and `/hooks/github-app` on the panel domain (via the relay → `panel.sock`).
   - The panel is public only on the panel domain over HTTPS, after an admin password exists (`SEC-2`); the loopback listener stays unpublished.
2. **Browser → Panel (panel domain)**:
   - Protected by TLS, the password (+ optional TOTP), `Host` = panel domain, exact `Origin` (`https://<domain>`), the `Content-Type` check, a `__Host-` `Secure` `HttpOnly` `SameSite=Strict` cookie, the login rate limit, Traefik's login rate limit and the fail2ban jail (`PNL-1`, `PNL-2`, `HOST-8`); Traefik's public entry points trust no client-supplied `X-Forwarded-For`/`X-Real-Ip`.
   **Workstation → recovery (`127.0.0.1:7070` via SSH tunnel)**:
   - Protected by SSH key auth + `Host` check (`127.0.0.1`/`localhost`) + exact `Origin` (`scheme://host:port`) + `Content-Type: application/json` on mutating requests with a body (`SEC-3`, `S1`), `HttpOnly; SameSite=Strict` session cookie (`ADM-3`, `SEC-7`), and serialized per-client login rate limiting with bounded Argon2id concurrency (`ADM-2`, `DEC-51`).
3. **GitHub → `panel.sock`**:
   - The daemon accepts only `POST /hooks/github-app` with `<= 25 MiB` body on that path (`GHA-8`, `SEC-11`).
   - Daemon verifies `X-Hub-Signature-256` HMAC-SHA256 before parsing JSON/form payloads (`SEC-11`), ignores non-`push`/`installation*` events (`SEC-12`), dedupes `X-GitHub-Delivery` (`SEC-13`), and applies a per-repo burst rate limit (`SEC-13`).
4. **Daemon (`server`, UID 1001, non-root `SEC-1`) → App Containers (rootless Podman)**:
   - App containers run unprivileged on the network of their project, and public apps also on `web`, with `NoNewPrivileges=true`, `DropCapabilities=true`, and an explicit allowlist of safe capabilities (`internal/quadlet/validate.go`).
   - Loopback on the host is blocked from app containers (`--no-map-gw`, proven in M0 §4).
   - Secrets are passed via `0600` systemd `EnvironmentFile`s per release, never baked into container images (`SEC-19`).
   - Named Podman volumes live under rootless Podman storage (`~/.local/share/containers/storage/volumes/`); host bind mounts remain forbidden (`SEC-19`).
5. **App containers → Database containers (the project's network, `NET-1`)**:
   - A database has no Traefik route and no host port (`SEC-4`); apps reach it by its name through Podman's DNS.
   - Every container of the same project can open a connection to it; other projects and `web` cannot (`isolate=strict`, checked at every start of the daemon). While a project still shares `web`, because it has a link to another project or a step failed, every container on the server can; the project's page and the health checks say so. The generated 32-byte password is the boundary (`DB-3`); the connection is not encrypted inside the server.
   - Inside the database container, local connections need no password. Only user `server` can run commands there (`podman exec`).
   - Apps and databases are reached by their service name (`NET-1`). Names that would collide with another container's DNS name (`hook-relay`, `traefik`, `pebble`, `app-*`, `db-*`, `vol-*`, `dg-*`) are refused (`NET-3`): two containers with one name share its DNS answers, so an app named `hook-relay` would receive panel traffic.
6. **Browser → volumes and databases (uploads, `VOL-9`, `DB-10`)**:
   - Needs a panel session and the same `Origin` as every change; the part routes are the only ones besides the dump that take a non-JSON body (`SEC-3`), and they raise the body limit (≤ 10 MiB per part) and the read deadline only after authentication (`SEC-15`).
   - Each part carries its SHA-256; the total size is fixed at the start and cannot grow; free disk is checked before and during; one upload per volume or database; staged files (`0700` folder) are removed when the upload ends, is cancelled, or is untouched for 24 hours.
   - Archives are extracted by dermaga's own binary with `os.Root` inside `podman unshare`: absolute paths, `..`, symlinks or hard links leaving the target, devices, FIFOs and sockets are refused before anything is written; set-user-ID and set-group-ID bits are cleared.
7. **Daemon → app containers (scheduled jobs, `JOB-1`–`JOB-7`)**:
   - Only the signed-in admin creates jobs and presses **Run now**; timers reach the daemon only over `daemon.sock` (0600). Commands are argument lists without a shell (`SEC-16`), run as the container's user in the app's live container, with a time limit, no overlap, masked output, and audit.

---

## 3. Mitigations by Threat Category

| Threat | Mitigation |
|---|---|
| **Privilege escalation / root compromise** | Daemon refuses root (`SEC-1`); installer hardens SSH (key-only, port 4222, fail2ban) with lockout guard (`LOCK-1`–`LOCK-5`); apps run rootless with dropped capabilities and `NoNewPrivileges=true`. |
| **Cross-origin / DNS rebinding / CSRF on panel** | `Host` restricted per listener (`127.0.0.1`/`localhost` on loopback, the panel domain on `panel.sock`) (`SEC-3`); mutating requests require exact `Origin` (`http://<loopback Host>`, port included, or `https://<panel domain>`) and reject non-JSON `Content-Type` (`415`); only the database dump route also takes a form, with the same `Origin` check (`DB-7`). |
| **Brute-force / OOM DoS on login** | Per-client login attempts serialized (`auth.RateLimiter.Begin`); Argon2id (`m=64 MiB`) capped at 2 concurrent hashes (`DEC-51`); optional TOTP (`ADM-4`); client address from Traefik's `X-Real-Ip` (spoofed headers ignored, tested); Traefik rate limit on the login route (`PNL-2`); fail2ban ban after repeated failures (`HOST-8`); 2FA banner (`ADM-7`). |
| **Formula injection through the activity file** | Names and commit messages come from outside; a CSV cell that starts with `=`, `+`, `-`, `@`, tab or return is written with a `'` in front (DEC-62). |
| **A website that sends the daemon inside (SSRF through `og:image`)** | https only; loopback, private and link-local ranges are refused at the moment of connecting, for each of at most 3 redirects; only the app's own host name goes to Traefik on this server, and only to port 443; limits on time, bytes and pixels before decoding; no SVG. Pictures are served only after sign-in, with a fixed type and `nosniff` (DEC-65). |
| **Leak of alert credentials** | The webhook address and the mail password are encrypted at rest and never sent back to the browser: the API returns `has_webhook`, the host name and `has_password`. Alerts never contain IP addresses. |
| **Credential stuffing / phishing of the panel** | Password ≥ 12 characters set at install (`INST-14`); TOTP offered on first login (`ADM-7`); sessions revocable (`ADM-5`); audit log of logins (`AUD-1`). |
| **Command / unit / Traefik injection** | All `exec.Command` calls use argument lists without a shell (`SEC-17`); git branch names validated (`git check-ref-format --branch` + `--end-of-options`); Quadlet/Traefik specs validated before rendering and dry-run/verified before switching (`APP-10`, `DEC-33`). |
| **Webhook spoofing / replay / flood** | Raw-body HMAC-SHA256 verified before parsing (`SEC-11`); `X-GitHub-Delivery` dedupe (`SEC-13`); burst limit (30) + `DEP-5` superseding. |
| **Supply chain / self-update tampering** | Release binaries verified against `checksums.txt` SHA-256 over HTTPS (`UPD-2`, `SEC-22`); automatic rollback on 60 s health timeout or 15 s restart (`UPD-3`); DB backed up via `VACUUM INTO` before migrations (`DEC-47`). |
| **Key loss / secret exposure** | `EnsureMasterKey` refuses to overwrite a missing `master.key` when DB holds encrypted secrets; build/API logs mask secrets $\ge 4$ chars (`DEC-36`); env vars and database credentials are never shown; one value is copied by an explicit, audited click in a signed-in session (`SEC-9`, `UI-5`, `DB-4`). |
| **Registry inspect / image pull abuse** | Image inspect and pull endpoints require an authenticated panel session, allow HTTPS registries only (max 3 redirects, no cross-host Bearer token forwarding), enforce strict request timeouts and response size caps (`http.MaxBytesReader`), verify `sha256:` digests, and return sanitized errors without echoing raw registry response bodies. |
| **Archive path traversal / disk filling (uploads)** | `os.Root` extraction inside `podman unshare`, refusing escaping paths, links, devices; SHA-256 per part; size fixed at the start; disk checked before and during against the `DISK` reserve; staging cleaned after 24 h; one upload per target; audit of start and outcome (`VOL-9`, `DB-10`). |
| **Scheduled command abuse** | Jobs and **Run now** need a panel session; no shell, argument lists only (`SEC-16`); time limit ≤ 24 h, no overlap, at most 20 jobs per app; output masked and capped at 64 KiB; changes audited (`JOB-1`–`JOB-7`). |
| **DNS name hijack** | Names exist only in the project's own network; `web` has no aliases of apps or databases. Names that collide with system or prefixed container names are refused (`NET-3`). |
| **One project attacks another** | A network per project with `isolate=strict` (`NET-1`); links and references to another project are refused by the API too. Left: public apps over `web` (§4). |
| **Oversized bodies through the relay** | The relay has no byte limit; every daemon route has a body limit by middleware, raised only by the upload and restore routes after authentication (`SEC-15`); the webhook keeps 25 MiB (`SEC-11`). |
| **Database exposure & dump exfiltration** | No route and no public port (`SEC-4`); off by default, a switch publishes it on `127.0.0.1` of the server only, for an SSH tunnel (DEC-59); then every local user of the server can try the password; random 32-byte password, encrypted at rest. The database container gets it as a file (`POSTGRES_PASSWORD_FILE` from a Podman secret), so it is in no command argument and not in that container's `podman inspect` (DEC-56). A dump needs a panel session and a same-origin `POST`, is audited at its start and end (`db_dump`, outcome and bytes), limited to one at a time per database and 15 minutes, and never stored on the server (`DB-7`). The Podman secret is removed with the database and restored from the encrypted credentials when it is missing. |

---

## 4. Accepted Risks for v1.0.0

1. **Release signing (owner decision 2026-12-03):** v1.0.0 trusts GitHub HTTPS + `checksums.txt` SHA-256 protected by the owner's 2FA-enabled GitHub account. Offline `ed25519` binary/checksum signing is deferred to v1.x.
2. **Containerfile symlinks in app repos:** `internal/builder` resolves Containerfile paths lexically within the repo clone. App repositories belong to the authenticated owner's GitHub App installation, so malicious repo symlinks are out of scope for v1.0.0.
3. **Secret masking threshold (`>= 4` chars, `DEC-36`):** Values shorter than 4 characters are not masked in build logs (to avoid redacting commit SHAs or common tokens); the UI warns under short values. Conversely, non-secret values $\ge 4$ chars (e.g. `3000`) are masked in build logs.
4. **In-memory coalesced pending push (`R1`):** When a push burst exceeds the per-repo webhook rate limit (`429`), the newest push is held in memory (`Handler.pendingPushes`) for the 2 s coalescing delay and is lost if the daemon restarts before it flushes. Acceptable: GitHub's delivery log allows manual Redeliver, and the next push deploys the latest commit.
5. **Public admin panel (2026-12-13, DEC-52):** reachable by anyone who knows the domain; protected by password, optional TOTP, rate limits and fail2ban (`PNL-1`, `PNL-2`, `HOST-8`).
6. **Shared ban scope:** a fail2ban ban blocks the address from every app on 80/443 (one public entry point); SSH stays reachable for `fail2ban-client unban` (`HOST-8`).
7. **Public apps reach each other over `web` (owner decision 2026-12-30, for v0.18.0):** Traefik has to reach every public app, so all of them are in `web`. An app of one project can therefore open a connection to a public app of another project when it is public itself: by its address in `web` and by its container name (`app-<name>-r<N>`), which Podman's DNS also answers. The short name and the address in the other project's network stay closed, and databases and internal-only apps are not in `web`, so they are closed in every way. Such a connection goes past Traefik: past basic auth, the security headers and the limits of the route, and to every port the app listens on, also one that has no domain. See point 14 for the address it can claim. An app that others must not reach should be internal-only; an app with something to protect needs its own sign-in, not only basic auth in Traefik. Inside one project, an app can open connections to a database it is not linked to; the password protects the data.
8. **A linked app holds its database's credentials:** `DATABASE_URL` and the `PG*` variables are in that app's `0600` env file and visible in `podman inspect` of the **app's** container, like every runtime variable. Podman's secret store (`0600`, user `server`) also holds the password in plaintext.
9. **The generated user is a PostgreSQL superuser:** the official image creates it that way, and extensions such as PostGIS need it. A compromised linked app can therefore read and change the whole database and run programs inside the database container, which stays rootless with limited capabilities.
10. **Backups are the owner's choice, and dermaga does not encrypt them:** scheduled database backups exist since v0.17.1, but only for a database where the owner set a schedule and a destination. A backup that stays on "This server" is lost with the server. The files are plain `pg_dump` output with all data of the database, on this server (`0600`) and in the S3 bucket, where only the bucket's access rules and its optional server-side encryption protect them. Files in volumes are not in these backups.
11. **Jobs and start commands run with the app's rights:** they can do anything the app can do inside its own container. The panel's admin is the server's owner, so this adds no new principal.
12. **Plaintext data at rest during uploads and restores:** staged upload parts and the database's last pre-restore dump (`DB-10`) are plaintext `0600` files on the server's disk, like volumes themselves.
13. **Both releases answer an app's alias during a blue-green switch:** internal callers may reach the new release before it is healthy or the old one while it drains; apps with volumes and internal-only apps use recreate and never overlap (`NET-1`).
14. **`X-Forwarded-For` trust inside the server:** an app configured to trust the `web` subnet (so it sees the real client address from Traefik) also trusts every other container on `web`. A public app of another project can connect directly (point 7) and send any address in that header, so such an app must not use the visitor's address to decide who may do what.
