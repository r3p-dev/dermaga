# Threat Model (`dermaga` v1.0.0)

This document summarizes the assets, trust boundaries, threats, mitigations (`SEC-1`–`SEC-23`), and accepted risks for `dermaga` v1.0.0.

---

## 1. Assets

1. **Host & SSH access** (`server` user, SSH keys, sudo password, nftables, fail2ban).
2. **Master encryption key** (`~/.local/share/dermaga/master.key`, `0600`) and SQLite database (`dermaga.db`, `0600`).
3. **Secrets**: admin password hash (Argon2id), TOTP secret, GitHub App private key & webhook secret, per-app encrypted environment variables (`env_versions`).
4. **Control plane & traffic**: panel HTTP listener (`127.0.0.1:7070`), daemon recovery Unix socket (`daemon.sock`), webhook Unix socket (`hooks.sock`), Traefik dynamic routes, and ACME certificates (`acme.json`).

---

## 2. Trust Boundaries

1. **Public Internet → Traefik (`:80`, `:443` TCP/UDP)**:
   - Unauthenticated visitors reach app containers and `/hooks/github-app` (via `hook-relay` → `hooks.sock`).
   - Panel (`127.0.0.1:7070`) is never published externally (`SEC-2`, enforced by nftables + loopback bind).
2. **Workstation → Panel (`127.0.0.1:7070` via SSH tunnel)**:
   - Protected by SSH key auth + `Host` check (`127.0.0.1`/`localhost`) + exact `Origin` (`scheme://host:port`) + `Content-Type: application/json` on mutating requests with a body (`SEC-3`, `S1`), `HttpOnly; SameSite=Strict` session cookie (`ADM-3`, `SEC-7`), and serialized per-client login rate limiting with bounded Argon2id concurrency (`ADM-2`, `DEC-51`).
3. **GitHub → `hooks.sock`**:
   - `hook-relay` forwards only `POST /hooks/github-app` with `<= 25 MiB` body (`GHA-8`, `SEC-11`).
   - Daemon verifies `X-Hub-Signature-256` HMAC-SHA256 before parsing JSON/form payloads (`SEC-11`), ignores non-`push`/`installation*` events (`SEC-12`), dedupes `X-GitHub-Delivery` (`SEC-13`), and applies a per-repo burst rate limit (`SEC-13`).
4. **Daemon (`server`, UID 1001, non-root `SEC-1`) → App Containers (rootless Podman)**:
   - App containers run unprivileged on `web` network with `NoNewPrivileges=true`, `DropCapabilities=true`, and an explicit allowlist of safe capabilities (`internal/quadlet/validate.go`).
   - Loopback on the host is blocked from app containers (`--no-map-gw`, proven in M0 §4).
   - Secrets are passed via `0600` systemd `EnvironmentFile`s per release, never baked into container images (`SEC-19`).

---

## 3. Mitigations by Threat Category

| Threat | Mitigation |
|---|---|
| **Privilege escalation / root compromise** | Daemon refuses root (`SEC-1`); installer hardens SSH (key-only, port 4222, fail2ban) with lockout guard (`LOCK-1`–`LOCK-5`); apps run rootless with dropped capabilities and `NoNewPrivileges=true`. |
| **Cross-origin / DNS rebinding / CSRF on panel** | `Host` restricted to `127.0.0.1`/`localhost` (`SEC-3`); mutating requests require exact `Origin` (`http://<Host>`, port included) and reject non-JSON `Content-Type` (`415`). |
| **Brute-force / OOM DoS on login** | Per-client login attempts serialized (`auth.RateLimiter.Begin`); Argon2id (`m=64 MiB`) capped at 2 concurrent hashes (`DEC-51`); optional TOTP (`ADM-4`). |
| **Command / unit / Traefik injection** | All `exec.Command` calls use argument lists without a shell (`SEC-17`); git branch names validated (`git check-ref-format --branch` + `--end-of-options`); Quadlet/Traefik specs validated before rendering and dry-run/verified before switching (`APP-10`, `DEC-33`). |
| **Webhook spoofing / replay / flood** | Raw-body HMAC-SHA256 verified before parsing (`SEC-11`); `X-GitHub-Delivery` dedupe (`SEC-13`); burst limit (30) + `DEP-5` superseding. |
| **Supply chain / self-update tampering** | Release binaries verified against `checksums.txt` SHA-256 over HTTPS (`UPD-2`, `SEC-22`); automatic rollback on 60 s health timeout or 15 s restart (`UPD-3`); DB backed up via `VACUUM INTO` before migrations (`DEC-47`). |
| **Key loss / secret exposure** | `EnsureMasterKey` refuses to overwrite a missing `master.key` when DB holds encrypted secrets; build/API logs mask secrets $\ge 4$ chars (`DEC-36`); env vars revealed only after password re-auth (`SEC-18`). |

---

## 4. Accepted Risks for v1.0.0

1. **Release signing (owner decision 2026-12-03):** v1.0.0 trusts GitHub HTTPS + `checksums.txt` SHA-256 protected by the owner's 2FA-enabled GitHub account. Offline `ed25519` binary/checksum signing is deferred to v1.x.
2. **Containerfile symlinks in app repos:** `internal/builder` resolves Containerfile paths lexically within the repo clone. App repositories belong to the authenticated owner's GitHub App installation, so malicious repo symlinks are out of scope for v1.0.0.
3. **Secret masking threshold (`>= 4` chars, `DEC-36`):** Values shorter than 4 characters are not masked in build logs (to avoid redacting commit SHAs or common tokens); the UI warns under short values. Conversely, non-secret values $\ge 4$ chars (e.g. `3000`) are masked in build logs.
4. **In-memory coalesced pending push (`R1`):** When a push burst exceeds the per-repo webhook rate limit (`429`), the newest push is held in memory (`Handler.pendingPushes`) for the 2 s coalescing delay and is lost if the daemon restarts before it flushes. Acceptable: GitHub's delivery log allows manual Redeliver, and the next push deploys the latest commit.
