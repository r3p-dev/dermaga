# Operations Guide (`dermaga` v1.0.0)

Day-2 operations, backups, updates, diagnostics, and recovery for a `dermaga` server.

---

## 1. Accessing the Panel

The web panel listens only on `127.0.0.1:7070` (`SEC-2`). From your workstation:

```bash
# Printed once by `dermaga panel` on the server (adds `Host dermaga` to ~/.ssh/config):
ssh dermaga
# Then open http://127.0.0.1:7070
```

Or open a manual tunnel:

```bash
ssh -N -L 7070:127.0.0.1:7070 server@<server-ip> -p 4222
```

---

## 2. Health Checks & Diagnostics

- **Panel:** **Settings → Health** runs live checks (lingering, subids, sockets, Podman, Traefik owner/file provider/image, clock, disk, GitHub App reachability, certificates, DNS).
- **CLI:**
  ```bash
  dermaga doctor
  ```
- **Logs:**
  ```bash
  journalctl --user -u dermaga.service -n 100 --no-pager
  journalctl --user -u traefik.service -n 100 --no-pager
  journalctl --user -u app-<name>-r<N>.service -n 100 --no-pager
  ```

---

## 3. Backups & Critical Files

All persistent state lives under `~/.local/share/dermaga/` (for user `server`):

| Path | Purpose | Notes |
|---|---|---|
| `master.key` | 32-byte AES-256-GCM master key (`0600`) | **Back up offline.** If missing while `dermaga.db` has encrypted secrets, `dermaga` refuses to start rather than generating a new key. |
| `dermaga.db` | SQLite state (apps, deployments, domains, audit log, encrypted secrets) | Automatic `VACUUM INTO` backup (`dermaga.db.before-<version>`, newest 3 kept) before every schema migration. |
| `traefik/acme.json` | Let's Encrypt certificates & ACME account (`0600`) | Keep to avoid ACME rate limits when rebuilding. |

Manual consistent DB snapshot:

```bash
sqlite3 ~/.local/share/dermaga/dermaga.db "VACUUM INTO '/tmp/dermaga-backup.db'"
```

---

## 4. Updating & Rolling Back

- **From the panel (`UPD-1`–`UPD-3`):** **Settings → Updates** → **Check for updates** → **Update**.
  - Stable servers see only stable releases; pre-release servers see pre-releases too.
  - Refused while a deployment, rollback, or route change is running, or at $\ge 95\%$ disk usage.
  - Binary SHA-256 is verified against `checksums.txt`. If the new binary does not answer `/api/health` within 60 s or systemd restarts it within 15 s, `dermaga` automatically restores `dermaga.previous` and any pre-migration DB backup.
- **From the installer (`UPD-4`):** Re-running `install.sh` of a newer release hands the verified binary to the running daemon's update job (same automatic restore).
- **Manual rollback (`dermaga update rollback`):**
  ```bash
  ~/.local/bin/dermaga update rollback
  ```
  Restores `dermaga.previous` (and the matching `dermaga.db.before-<version>` backup if the newer binary migrated the schema). Running it a second time goes forward again.

---

## 5. Disk Management

- Daily cleanup and post-deploy cleanup prune dangling images, build cache, build logs beyond the last 20 releases per app, orphan git mirrors, and idle build workspaces (`DISK-1`, `DISK-2`).
- **System** page (`/system`) shows the 5-category disk breakdown and provides a safe **Clean up** button (never deletes live or rollback releases).
- New builds are refused at $\ge 95\%$ disk usage (or if disk usage cannot be read) while running apps keep serving (`DISK-3`).

---

## 6. Password & TOTP Recovery

If locked out of the panel, run on the server over SSH:

```bash
# Reset admin password (revokes all active sessions; minimum 8 characters)
dermaga admin set-password

# Disable TOTP two-factor authentication
dermaga admin totp disable
```
