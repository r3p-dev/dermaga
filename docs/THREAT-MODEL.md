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
   - App containers run unprivileged on `web` network with `NoNewPrivileges=true`, `DropCapabilities=true`, and an explicit allowlist of safe capabilities (`internal/quadlet/validate.go`).
   - Loopback on the host is blocked from app containers (`--no-map-gw`, proven in M0 §4).
   - Secrets are passed via `0600` systemd `EnvironmentFile`s per release, never baked into container images (`SEC-19`).
   - Named Podman volumes live under rootless Podman storage (`~/.local/share/containers/storage/volumes/`); host bind mounts remain forbidden (`SEC-19`).
5. **App containers → Database containers (network `web`)**:
   - A database has no Traefik route and no host port (`SEC-4`); apps reach it as `db-<name>` through Podman's DNS.
   - Every container on `web` can open a connection to it. The generated 32-byte password is the boundary (`DB-3`); the connection is not encrypted inside the server.
   - Inside the database container, local connections need no password. Only user `server` can run commands there (`podman exec`).

---

## 3. Mitigations by Threat Category

| Threat | Mitigation |
|---|---|
| **Privilege escalation / root compromise** | Daemon refuses root (`SEC-1`); installer hardens SSH (key-only, port 4222, fail2ban) with lockout guard (`LOCK-1`–`LOCK-5`); apps run rootless with dropped capabilities and `NoNewPrivileges=true`. |
| **Cross-origin / DNS rebinding / CSRF on panel** | `Host` restricted per listener (`127.0.0.1`/`localhost` on loopback, the panel domain on `panel.sock`) (`SEC-3`); mutating requests require exact `Origin` (`http://<loopback Host>`, port included, or `https://<panel domain>`) and reject non-JSON `Content-Type` (`415`); only the database dump route also takes a form, with the same `Origin` check (`DB-7`). |
| **Brute-force / OOM DoS on login** | Per-client login attempts serialized (`auth.RateLimiter.Begin`); Argon2id (`m=64 MiB`) capped at 2 concurrent hashes (`DEC-51`); optional TOTP (`ADM-4`); client address from Traefik's `X-Real-Ip` (spoofed headers ignored, tested); Traefik rate limit on the login route (`PNL-2`); fail2ban ban after repeated failures (`HOST-8`); 2FA banner (`ADM-7`). |
| **Credential stuffing / phishing of the panel** | Password ≥ 12 characters set at install (`INST-14`); TOTP offered on first login (`ADM-7`); sessions revocable (`ADM-5`); audit log of logins (`AUD-1`). |
| **Command / unit / Traefik injection** | All `exec.Command` calls use argument lists without a shell (`SEC-17`); git branch names validated (`git check-ref-format --branch` + `--end-of-options`); Quadlet/Traefik specs validated before rendering and dry-run/verified before switching (`APP-10`, `DEC-33`). |
| **Webhook spoofing / replay / flood** | Raw-body HMAC-SHA256 verified before parsing (`SEC-11`); `X-GitHub-Delivery` dedupe (`SEC-13`); burst limit (30) + `DEP-5` superseding. |
| **Supply chain / self-update tampering** | Release binaries verified against `checksums.txt` SHA-256 over HTTPS (`UPD-2`, `SEC-22`); automatic rollback on 60 s health timeout or 15 s restart (`UPD-3`); DB backed up via `VACUUM INTO` before migrations (`DEC-47`). |
| **Key loss / secret exposure** | `EnsureMasterKey` refuses to overwrite a missing `master.key` when DB holds encrypted secrets; build/API logs mask secrets $\ge 4$ chars (`DEC-36`); env vars and database credentials are revealed only by an explicit, audited click in a signed-in session (`SEC-9`, `UI-5`, `DB-4`). |
| **Registry inspect / image pull abuse** | Image inspect and pull endpoints require an authenticated panel session, allow HTTPS registries only (max 3 redirects, no cross-host Bearer token forwarding), enforce strict request timeouts and response size caps (`http.MaxBytesReader`), verify `sha256:` digests, and return sanitized errors without echoing raw registry response bodies. |
| **Database exposure & dump exfiltration** | No route and no host port (`SEC-4`); random 32-byte password, encrypted at rest. The database container gets it as a file (`POSTGRES_PASSWORD_FILE` from a Podman secret), so it is in no command argument and not in that container's `podman inspect` (DEC-56). A dump needs a panel session and a same-origin `POST`, is audited at its start and end (`db_dump`, outcome and bytes), limited to one at a time per database and 15 minutes, and never stored on the server (`DB-7`). The Podman secret is removed with the database and restored from the encrypted credentials when it is missing. |

---

## 4. Accepted Risks for v1.0.0

1. **Release signing (owner decision 2026-12-03):** v1.0.0 trusts GitHub HTTPS + `checksums.txt` SHA-256 protected by the owner's 2FA-enabled GitHub account. Offline `ed25519` binary/checksum signing is deferred to v1.x.
2. **Containerfile symlinks in app repos:** `internal/builder` resolves Containerfile paths lexically within the repo clone. App repositories belong to the authenticated owner's GitHub App installation, so malicious repo symlinks are out of scope for v1.0.0.
3. **Secret masking threshold (`>= 4` chars, `DEC-36`):** Values shorter than 4 characters are not masked in build logs (to avoid redacting commit SHAs or common tokens); the UI warns under short values. Conversely, non-secret values $\ge 4$ chars (e.g. `3000`) are masked in build logs.
4. **In-memory coalesced pending push (`R1`):** When a push burst exceeds the per-repo webhook rate limit (`429`), the newest push is held in memory (`Handler.pendingPushes`) for the 2 s coalescing delay and is lost if the daemon restarts before it flushes. Acceptable: GitHub's delivery log allows manual Redeliver, and the next push deploys the latest commit.
5. **Public admin panel (2026-12-13, DEC-52):** reachable by anyone who knows the domain; protected by password, optional TOTP, rate limits and fail2ban (`PNL-1`, `PNL-2`, `HOST-8`).
6. **Shared ban scope:** a fail2ban ban blocks the address from every app on 80/443 (one public entry point); SSH stays reachable for `fail2ban-client unban` (`HOST-8`).
7. **Apps and databases share network `web`:** an app can open connections to a database it is not linked to, as it can to other apps; the password protects the data. Separate networks per project are not planned for 0.x.
8. **A linked app holds its database's credentials:** `DATABASE_URL` and the `PG*` variables are in that app's `0600` env file and visible in `podman inspect` of the **app's** container, like every runtime variable. Podman's secret store (`0600`, user `server`) also holds the password in plaintext.
9. **The generated user is a PostgreSQL superuser:** the official image creates it that way, and extensions such as PostGIS need it. A compromised linked app can therefore read and change the whole database and run programs inside the database container, which stays rootless with limited capabilities.
10. **No scheduled backups yet:** data loss on the server is covered only by dumps the owner downloaded (`DB-7`). A dump holds all data of the database; protecting the downloaded file is up to the owner.
