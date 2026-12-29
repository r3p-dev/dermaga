# Install, host and access

Everything from "I have a fresh VPS" to "I am logged in to the panel".

---

## 1. Before install (`INST`)

- **INST-1** The README has a short **"Before you start"** section:
  - a new VPS with **Debian 13** (x86_64 or ARM, 2 GB RAM minimum) and a domain the user can add DNS
    records to;
  - **before installing, create an A record (and AAAA if the server has IPv6) for the panel domain**,
    for example `panel.example.com` → the server's IP;
  - **add your laptop's SSH key when you create the VPS** (most providers ask on the create page):
    that is how the installer knows it is you;
  - no key yet: step by step for Linux, macOS and Windows 10+ (check for `~/.ssh/id_ed25519.pub`,
    `ssh-keygen -t ed25519`, show it with `cat`, paste it at the provider), explaining that the
    private file never leaves the laptop and should be backed up;
  - a VPS created with a root password only is fine too: the installer asks for the key.

## 2. Installer (`INST`)

One command, from a GitHub release asset:
`curl -fsSL https://github.com/r3p-dev/dermaga/releases/download/<tag>/install.sh | sudo bash`.

- **INST-2** Debian 13 only; refuses other systems with a clear message. Idempotent: re-running is
  safe and a no-op when nothing changed.
- **INST-3** **Interactive, no config file.** Prompts read from the terminal even when the script is
  piped. Every prompt shows its default; Enter accepts it. Questions only where no safe default
  exists. Without a terminal and without the automation flags, it stops with a clear message.
- **INST-4** A non-interactive path (a config file plus "yes to defaults") exists for the VM test
  harness. Users are never told to use it. The panel domain can also be given as `--domain`; in the
  non-interactive path the panel password comes from a root-only file named in the config
  (`PANEL_PASSWORD_FILE`), which the installer deletes after reading it; the password never appears in
  an argument, the environment, a log or evidence.
- **INST-5** **SSH key for user `server`**: collects the keys already authorised for root or the sudo
  user, marks the one used for the current login, shows type, fingerprint and comment, and asks "Use
  this key?" (one key) or a numbered choice (several; default = the current one). No key → explains
  how to create one **on the laptop** and accepts a pasted public key, validated, until valid or
  aborted.
- **INST-6** Asks for the SSH port (default 4222). Detects the server's public IP from the default-route
  interface (global IPv4 and IPv6) without calling third-party services (`NFR-8`); if private (RFC 1918,
  100.64.0.0/10) or if no public IPv4 is detected, it explains the situation and prompts the user for the
  public IP. Stored in settings and editable in Settings. No question about GitHub.
- **INST-7** Shows a short plan of what it will change before changing anything.
- **INST-8** Refuses to continue when something already listens on :80 or :443, and says what.
- **INST-9** Installs Podman, Traefik, git and curl; downloads the dermaga binary for the
  architecture and **aborts if its SHA-256 checksum cannot be verified**.
- **INST-10** *(Removed from v1.0.0 by owner decision, 2026-11-17.)* No GitHub SSH host keys are
  pinned: dermaga reaches GitHub only over HTTPS with the GitHub App (`GHA-5`). Pinning returns
  together with deploy keys as an alternative to the GitHub App (`summary.md` §7).
- **INST-11** Creates the dermaga user service, enables lingering, starts it, runs the `doctor`
  checks (`DOC-1`) and shows the result.
- **INST-12** Prints at the end: the panel URL, the laptop command for SSH (`LAP-1`), and "Lost this?
  Run `dermaga panel` on the server."
- **INST-13** **Panel domain.** The installer asks for the panel domain (from the terminal, or
  `--domain`). Right after it detects the server's address and before it changes anything, it checks
  that the domain's A record (and AAAA, if one exists) points to this server; if not, it stops, shows
  the exact record to create and says to run the same command again. An AAAA record that points
  elsewhere is an error (it breaks Let's Encrypt). It also asks for an optional Let's Encrypt e-mail
  (Enter skips). The panel domain can be changed later in Settings → General with the same check and the
  same proof as a route change (`APP-10`).
- **INST-14** **One password.** The installer asks once for a password of at least 12 characters, typed
  twice. It becomes the sudo password of `server` (unless sudo is passwordless, `HOST-7`) and the panel
  admin password (argon2id). The password never appears in an argument, the environment, a log, a file
  left behind or evidence; with `--yes` it comes from `PANEL_PASSWORD_FILE` (`INST-4`), and without one
  the installer stops. A re-run keeps an existing admin password and an existing sudo password and asks
  for neither.

## 3. Host hardening (`HOST`)

The installer gives at least every guarantee `vps-setup.sh` gives, and weakens none.

- **HOST-1** Exactly one Linux user, `server`, who owns every container.
- **HOST-2** SSH: key-only on the chosen port, modern algorithms, `AllowUsers server`,
  `LogLevel VERBOSE`, root login off, TCP forwarding `local` only, no stream-local forwarding.
- **HOST-3** nftables default-deny with only the SSH port, 80/tcp, 443/tcp and 443/udp open; never
  restarted in a way that drops the current session.
- **HOST-4** fail2ban for sshd and for failed panel logins (`HOST-8`), plus recidive.
- **HOST-5** sysctl hardening, unattended security upgrades, zram swap, synchronised clock.
- **HOST-6** Rootless Podman with Quadlet under the systemd user manager; Traefik v3 with socket
  activation for :80/:443 (TCP 80 via `traefik-http.socket`, and TCP + UDP 443 via `traefik-https.socket`
  with shared `FileDescriptorName=websecure` for HTTP/3, verified in M0 on production and `dermaga-vm`),
  file provider only; no container gets the Podman socket.
- **HOST-7** Recommends a sudo password for `server` and explains why. Without one (passwordless
  sudo), the installer still asks for the panel password (`INST-14`).
- **HOST-8** **fail2ban for panel logins.** Every failed panel login writes one fixed log line with the
  client address taken from Traefik. A fail2ban jail bans an address after 10 failures in 10 minutes,
  for 1 hour, on 80/tcp, 443/tcp and 443/udp only; recidive counts only sshd bans, so a panel ban
  never reaches SSH and SSH stays reachable for `fail2ban-client unban`. A ban also blocks that address from the apps; recovery is documented in
  `docs/OPERATIONS.md`.

## 4. Lockout guard and laptop access (`LOCK`, `LAP`)

- **LOCK-1** The new SSH port and key-only login for `server` are configured while the old port and
  the current login method **stay open**. sshd config is validated before reload.
- **LOCK-2** The installer says: "Open a NEW terminal on your laptop and run
  `ssh -p <port> server@<ip>`. Keep this window open." It warns that a provider-level firewall may
  need the port opened.
- **LOCK-3** It waits (default 10 minutes) until it sees a successful key login as `server` on the
  new port, and continues by itself. Typing `yes` is the manual fallback.
- **LOCK-4** Only then are the old port, password login and root login closed.
- **LOCK-5** Timeout, Ctrl+C or a closed window leave the old access path intact; the installer
  explains how to resume (re-running is safe).
- **LAP-1** **Laptop command**: one command, pasteable in bash, zsh and fish, that creates `~/.ssh`
  if needed, backs up an existing `~/.ssh/config` once, adds a marked `Host dermaga` block (host,
  port, user `server`, `LocalForward 7070 127.0.0.1:7070`, keep-alive) only if the marker is not
  there yet (uses `dermaga-<hostname>` if a `Host dermaga` already exists), and prints "Saved. From
  now on: `ssh dermaga` for a shell. The panel is at https://<panel domain>; if it is ever unreachable,
  `ssh dermaga` and open http://localhost:7070". The `LocalForward` is the recovery tunnel for when the
  panel domain is broken.
- **LAP-2** `ssh dermaga` gives a shell **and** the recovery tunnel to the panel; a second session still opens a shell
  and only warns that 7070 is in use.
- **LAP-3** **Settings → General** shows the same command and block at any time, with the server's real
  SSH port and address, plus how to connect from Windows.

## 5. First-run setup (`SETUP`)

*(Removed 2026-12-13: the installer sets the admin password (`INST-14`) and the panel domain
(`INST-13`); there is no setup mode and no setup token. The IDs are not reused.)*

- **SETUP-1** *(Removed 2026-12-13.)*
- **SETUP-2** *(Removed 2026-12-13.)*
- **SETUP-3** *(Removed 2026-12-13.)*

## 6. Admin login and sessions (`ADM`)

- **ADM-1** One admin password (argon2id, at least 12 characters), first set by the installer
  (`INST-14`). Optional TOTP (RFC 6238), offered after the first login (`ADM-7`).
- **ADM-2** Login rate limiting with backoff.
- **ADM-3** Sessions: idle timeout 12 h, absolute 7 d; logout ends the session on the server.
- **ADM-4** **Settings → Security**: change the password, enable or disable TOTP, each requiring
  re-authentication (current password, plus a current TOTP code when TOTP is on), except starting two-step
  sign-in within 10 minutes of signing in (`ADM-7`). Changing the password ends every other session. Settings
  → Security says in one sentence that the panel password is separate from the server's Linux password after
  install, and that changing one never changes the other.
- **ADM-5** **Settings → Sessions** lists active sessions and offers "log out everywhere".
- **ADM-6** Recovery from a shell on the server: `dermaga admin set-password`,
  `dermaga admin totp disable`; the Linux password with `passwd`.
- **ADM-7** **Reminder for two-step sign-in.** Until TOTP is on, "Worth doing" on Home has a row that opens
  the page with the QR code. It cannot be hidden, and there is no banner on other pages. Within 10 minutes
  of signing in, that session sees the QR code without a second password; turning TOTP off always asks.

## 7. Moving from `vps-setup.sh` (`MIG`)

- **MIG-1** A guide (`docs/MIGRATING-FROM-VPS-SETUP.md`) moves a server set up with `vps-setup.sh`
  (apps routed by Traefik labels) to dermaga, using the real paths, unit names and Traefik layout of
  `vps-setup.sh`: install dermaga alongside, switch to dermaga's Traefik with a bridge that keeps the old
  containers serving (`dermaga migrate bridge`), then move the apps into dermaga one by one and remove
  the old units (DEC-49: dermaga proves every deploy through its own Traefik, so apps cannot move first).
- **MIG-2** Measured downtime per app, and a tested rollback path back to the label-based setup.
- **MIG-3** Rehearsed on `dermaga-vm` (snapshot `vps-setup`) with portfolio and Kapturae before the
  owner runs it on the production VPS.

## 8. Public panel (`PNL`)

- **PNL-1** The panel is served by Traefik on the panel domain (`INST-13`) over HTTPS only (HTTP
  redirects). It answers there only after an admin password exists. Other `Host` values get 404.
  Mutating requests need `Origin: https://<panel domain>`. The session cookie is `Secure`, `HttpOnly`,
  `SameSite=Strict`, with the `__Host-` prefix. Traefik's public entry points trust no client-supplied
  `X-Forwarded-For` or `X-Real-Ip`. Loopback `127.0.0.1:7070` stays for recovery through `ssh`
  (`LAP-1`).
- **PNL-2** The panel route gets the server default security headers plus a strict CSP, and a separate
  rate limit on the login route in front of the daemon's own limit (`ADM-2`).
