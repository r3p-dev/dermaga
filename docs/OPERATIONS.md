# Operations Guide (`dermaga` v1.0.0)

Day-2 operations, backups, updates, diagnostics, and recovery for a `dermaga` server.

---

## 1. Accessing the Panel

The panel answers on `https://<panel domain>` (`PNL-1`), set by the installer and changed in
**Settings → Panel**; GitHub's pushes arrive there too (`GHA-9`). Traefik passes it to the daemon through
`hook-relay` and `panel.sock`, which answers nothing until an admin password exists. If the panel domain
is unreachable, the daemon still listens on `127.0.0.1:7070` (`SEC-2`). From your workstation:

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

- **Panel:** **Server** runs live checks (memory, restart, firewall, fail2ban, security updates, lingering, subids, sockets, Podman, Traefik owner/file provider/image, clock, disk, GitHub App reachability, certificates, DNS).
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

All persistent state lives under `~/.local/share/dermaga/` (for user `server`), except the master key which lives under `~/.config/dermaga/master.key`:

| Path | Purpose | Notes |
|---|---|---|
| `~/.config/dermaga/master.key` | 32-byte AES-256-GCM master key (`0600`) | **Back up offline.** If missing while `dermaga.db` has encrypted secrets, `dermaga` refuses to start rather than generating a new key. |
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
  Going back from `v0.18.0` or later to an older version first puts every app and database back in the shared network `web`; when that fails, nothing changes. Do not go back by replacing the binary by hand: the older version refuses the newer database (see the upgrade notes in `CHANGELOG.md`).

---

## 5. Disk Management

- Daily cleanup and post-deploy cleanup prune dangling images, build cache, build logs beyond the last 20 releases per app, orphan git mirrors, and idle build workspaces (`DISK-1`, `DISK-2`).
- **Server** page (`/server`) shows what takes up space and has a safe **Clean up old versions** button (never deletes live or rollback releases).
- New builds are refused at $\ge 95\%$ disk usage (or if disk usage cannot be read) while running apps keep serving (`DISK-3`).

---

## 6. Password & TOTP Recovery

If locked out of the panel, run on the server over SSH:

```bash
# Reset admin password (revokes all active sessions; at least 12 characters)
dermaga admin set-password

# Disable TOTP two-factor authentication
dermaga admin totp disable
```

### Banned after failed logins (`HOST-8`)

Ten failed panel logins from one address within 10 minutes ban it for an hour on ports 80 and 443
(fail2ban jail `dermaga-panel`, which reads the line `dermaga: panel login failed from <address>` from
the daemon's journal). SSH stays open, so lift the ban from the server:

```bash
sudo fail2ban-client status dermaga-panel            # banned addresses
sudo fail2ban-client set dermaga-panel unbanip <address>
```

Panel bans never escalate: the installer's `recidive` jail counts only `sshd` bans. Three `sshd` bans
within a day ban that address on **every** port, SSH included, for a week. From a banned address, use the
provider's console: `sudo fail2ban-client set recidive unbanip <address>`.
