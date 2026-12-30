# Development & Test Environment Setup

This document describes the environment setup for developing and testing **Dermaga**, including the development workstation, the test virtual machine (`dermaga-vm`), libvirt snapshots, the test GitHub App, webhook forwarding via smee/gosmee, and teardown procedures.

---

## 1. Development Workstation Setup

Dermaga's build and development workflow requires:

- **Operating System:** Linux (Debian, Fedora, Ubuntu, or Arch) with systemd and KVM/libvirt virtualization support.
- **Go Toolchain:** Go 1.27+ (standard library first, single static binary compiled with `CGO_ENABLED=0`; pinned in `go.mod` and CI).
- **JavaScript Toolchain:**
  - **Bun:** `bun` v1.4.4+ (used for building the SvelteKit 3 UI and producing `bun.lock`; pinned in CI).
  - **Node.js:** Node `v22+` / `v24` (LTS) for auxiliary tools and language servers.
- **System Utilities:** `make`, `git`, `curl`, `jq`, `libvirt-clients` (`virsh`), `virt-install`.
- **SSH Configuration:** `~/.ssh/config` on the workstation has two entries for the test VM. The key
  `~/.ssh/dermaga-vm` is the one cloud-init put into the image for user `debian`:
  ```sshconfig
  # snapshot `fresh`: only cloud-init's user debian, sshd on port 22
  Host dermaga-vm-init
      HostName 192.168.122.217
      User debian
      IdentityFile ~/.ssh/dermaga-vm
      IdentitiesOnly yes

  # after vps-setup.sh or the dermaga installer: user server on port 4222
  Host dermaga-vm
      HostName 192.168.122.217
      Port 4222
      User server
      IdentityFile ~/.ssh/dermaga-vm
      IdentitiesOnly yes
  ```
  The workstation's config also has an unmarked `Host dermaga` entry for the VM, so the dermaga
  laptop command adds its block as `Host dermaga-dermaga-vm` there (`LAP-1`).

---

## 2. Test VM (`dermaga-vm`) & Libvirt Snapshots

### 2.1 Virtual Machine Topology
- **VM Name:** `dermaga-vm`
- **Guest OS:** Debian GNU/Linux 13 (Trixie), minimal cloud image (`amd64`).
- **Primary User:** `server` (UID 1001, member of `sudo` group, passwordless sudo). Agents still never run `sudo`
  without the owner's explicit approval (`AGENTS.md` "Never").
- **Systemd Lingering:** Enabled for user `server` (`loginctl enable-linger server`).
- **Network Stack:** Rootless Podman 5.4.2 + Netavark bridge network `web` (`10.89.0.0/24`) + Pasta rootless backend.
- **SSH Port:** OpenSSH server listens on port `4222` (configured per `vps-setup.sh`).

### 2.2 Baseline Snapshots
Two baseline snapshots exist in libvirt for `dermaga-vm`:
1. `fresh`: Minimal clean Debian 13 cloud image immediately post-cloud-init.
2. `vps-setup`: Hardened Debian 13 baseline running `vps-setup.sh` (sshd on port 4222, `server` lingering, Traefik v3 Quadlet units on network `web`, socket-activated on ports 80 and 443 TCP/UDP).

### 2.3 The Cloud-Init Placeholder ISO (Critical)
- **Path on Host:** `/var/lib/libvirt/boot/virtinst-w157g_3q-cloudinit.iso`
- **Why it exists:** When `dermaga-vm` was initially provisioned with `virt-install`, a temporary cloud-init ISO was created in `/var/lib/libvirt/boot/` and attached as CD-ROM device `sda`. When the initial snapshots (`fresh`, `vps-setup`) were taken, libvirt captured the domain hardware topology including this ISO file path. Host package management or `/tmp` cleaners subsequently deleted the temporary ISO.
- **Why it must not be deleted:** Libvirt enforces that all disk source paths recorded in a snapshot's XML must exist on the host filesystem when restoring that snapshot (even empty read-only CD-ROM devices). If missing, `virsh snapshot-revert` aborts with:
  ```text
  error: Cannot access storage file '/var/lib/libvirt/boot/virtinst-w157g_3q-cloudinit.iso': No such file or directory
  ```
  A persistent 0-byte placeholder file exists on the host with correct SELinux context:
  ```bash
  sudo touch /var/lib/libvirt/boot/virtinst-w157g_3q-cloudinit.iso
  sudo chmod 644 /var/lib/libvirt/boot/virtinst-w157g_3q-cloudinit.iso
  sudo restorecon /var/lib/libvirt/boot/virtinst-w157g_3q-cloudinit.iso
  ```
  **This file must never be removed.**
- **Prevention for Future VM Installations:**
  When provisioning future test VMs, always eject transient installer/cloud-init media before taking snapshots:
  ```bash
  virsh --connect qemu:///system change-media <vm-name> sda --eject --config
  ```
  Note that a live eject (`--live`) is ephemeral and is undone when reverting to an older snapshot.

### 2.4 Running `m3_check.sh access` Without Locking Out Your Workstation

`test/vm/m3_check.sh access` intentionally runs denied SSH login attempts (`server` with password auth disabled, `root`, and `debian`) to prove `sshd` rejects them. Those failed attempts trigger `fail2ban` (`sshd` jail) on `dermaga-vm` a few seconds later.

To prevent banning your workstation IP:
1. `m3_check.sh access` opens an SSH `ControlMaster` connection (`ControlPersist=120`) before the denied-login checks and records your workstation IP (`SSH_CLIENT`).
2. After the denied-login checks, it polls `fail2ban-client status sshd` until the ban settles, logs the status as proof that `fail2ban` works, and runs `fail2ban-client unban <workstation_ip>` over the existing `ControlMaster` socket.
3. Pass `DERMAGA_SUDO_PASS_FILE=<path-to-sudo-password-file>` when `server` uses a sudo password (as set by `drive_install.py`).
4. After `m3_check.sh access` finishes, wait at least 30 s from the last denied attempt and verify a fresh `ssh dermaga` connection.

---

## 3. Safe Reboot Procedure (ACPI Poweroff vs Guest Reboot)

### 3.1 The `virsh reboot` Pitfall
On `dermaga-vm`, `qemu-guest-agent` is **not installed**.
When `virsh reboot dermaga-vm` is executed without a guest agent, libvirt falls back to ACPI signal injection. Because standard x86 ACPI lacks a dedicated hardware reboot button, QEMU asserts the ACPI power button (`system_powerdown`).
On the Debian guest, `systemd-logind` intercepts this as `Power key pressed short.` and activates `poweroff.target`. When the guest shuts down via poweroff, QEMU executes its `<on_poweroff>destroy</on_poweroff>` policy, leaving the VM permanently in the `shut off` state rather than restarting.

### 3.2 Recommended Reboot Method
The only way to reboot `dermaga-vm` (owner rule; never `virsh reboot`, see §3.1): `sudo -S reboot` over SSH, with
the sudo password read from the gitignored file `tmp/vm-admin-password`, so it never appears on a command line or in
a log. Since M12 the installer sets one password for both `server`'s sudo and the panel's admin; the older
`tmp/evidence/M5/vm-sudo-pass.txt` is stale.
```bash
ssh dermaga-vm 'sudo -S reboot' < tmp/vm-admin-password
```
*Mechanism:* systemd activates `reboot.target`; the guest kernel's `kernel_restart()` signals a real reboot to QEMU,
which restarts the VM by itself (`<on_reboot>restart</on_reboot>`, set again after every revert, §7) in a few seconds.
The `server` user has no passwordless sudo after the installer (vps-setup.sh's `NOPASSWD` rule is removed in the
migration guide), so `sudo -n` fails. *(Rule: automated agents ask the owner before any command that needs sudo,
including guest reboots.)* Afterwards, wait until `ssh dermaga-vm uptime -s` shows a new boot time, then check that
dermaga, Traefik's sockets and the apps came back by themselves (`systemctl --user is-active dermaga.service
traefik-http.socket traefik-https.socket`, `podman ps`).

---

## 4. Test GitHub App & Webhook Forwarding

### 4.1 Manifest Flow
Dermaga connects to GitHub exclusively via a GitHub App created through the **GitHub App Manifest Flow**:
1. In **Settings → GitHub**, the panel generates a manifest JSON payload.
2. The user submits the manifest to GitHub via HTML form POST to `https://github.com/settings/apps/new`.
3. GitHub redirects back to `/settings/github/callback?code=...` with a temporary conversion code.
4. The panel exchanges the code via `POST /app-manifests/{code}/conversions` to receive the App ID, PEM private key, client credentials, and sets the webhook secret via `PATCH /app/hook/config`.

### 4.2 Webhook Forwarding Behind NAT (`gosmee`)
For local development or testing behind NAT where GitHub cannot deliver webhooks directly to the VM:
1. The owner creates a channel on [smee.io](https://smee.io) and hands its URL over in the
   environment variable `DERMAGA_SMEE_URL` or the gitignored file `tmp/smee-url`. The URL is never
   printed in logs, evidence or commits.
2. `gosmee` v0.32.1 (pinned in `docs/DEPENDENCIES.md` §5) runs on the workstation from
   `tmp/tools/bin/gosmee`.
3. Deliveries must go the public way: Traefik on the VM's 443, the panel domain's router, `hook-relay`,
   then `panel.sock` (since M12b; the hook domain's router and `hooks.sock` before). The panel on `localhost:7070` does **not** serve `/hooks/github-app`; the
   command that used to stand here (`gosmee client … http://localhost:7070/hooks/github-app`) could
   never deliver. The panel domain does not resolve on the workstation and the certificate comes
   from Pebble, so the forwarder must pin the name to the VM's IP and trust the Pebble root, as
   `curl --resolve <panel-domain>:443:192.168.122.217 --cacert <pebble root>` does. gosmee has no
   such options, so its `--exec` hook runs a forwarder that does exactly that (verified in M7b on
   `v0.7.0-rc.4`: real deliveries accepted, the same body with one byte changed refused with 401):
   ```fish
   tmp/tools/bin/gosmee client --nocolor --noReplay --exec $PWD/test/vm/gosmee-forward.sh (cat tmp/smee-url) http://127.0.0.1:9
   ```
   `test/vm/gosmee-forward.sh` posts `$GOSMEE_PAYLOAD_FILE` with `curl --data-binary` (byte for
   byte) and the GitHub headers from `$GOSMEE_HEADERS_FILE` (`Content-Type`, `User-Agent`,
   `X-GitHub-Event`, `X-GitHub-Delivery`, `X-GitHub-Hook-ID`, `X-Hub-Signature-256`) to
   `https://<panel-domain>/hooks/github-app` (`PANEL_DOMAIN`, default `panel.dermaga.test`), and logs only the event, delivery ID, body size and
   hash, and the HTTP status (to `tmp/evidence/M7/logs/` by default; the Pebble root is expected at
   `tmp/evidence/M7/pebble-minica.pem`; the script header lists the overrides). `--noReplay` keeps
   gosmee itself from posting anywhere; `http://127.0.0.1:9` is only a required placeholder. For the run the owner sets
   the GitHub App's webhook URL to the smee channel (secret unchanged) and afterwards back to
   `https://<panel-domain>/hooks/github-app`.
4. **Security Warning:** Smee channels are public and unauthenticated. **Never** point production webhooks or sensitive repositories at a public smee channel. Use smee strictly with throwaway test repositories.

---

## 5. Teardown Procedures

To reset the test environment cleanly after spikes or milestone verification:

1. **Stop Forwarding Services:**
   Terminate any running `gosmee` client processes on the host:
   ```bash
   killall gosmee 2>/dev/null || true
   ```
2. **Revert VM to Clean Baseline:**
   Revert `dermaga-vm` to the verified `vps-setup` snapshot *(Rule: automated agents must ask the project owner first before reverting or modifying snapshots)*:
   ```bash
   virsh --connect qemu:///system snapshot-revert dermaga-vm vps-setup
   virsh --connect qemu:///system start dermaga-vm
   ```
   *Post-revert verification:*
   ```bash
   ssh dermaga-vm uptime
   ```
3. **GitHub App Cleanup (Optional):**
   If a test GitHub App is no longer needed, delete it from GitHub under **Account Settings → Developer settings → GitHub Apps → [App Name] → Advanced → Delete GitHub App**.

---

## 6. Milestone M1 Setup & Operations

### 6.1 Building Binaries
Build the host binary and release binaries from the workspace root:
```bash
# Build static binary for current host architecture
make build

# Build static release binaries for both amd64 and arm64
make build-all
```
Binaries are placed in `bin/` (`bin/dermaga`, `bin/dermaga-linux-amd64`, `bin/dermaga-linux-arm64`).

### 6.2 Installing the Systemd User Service on `dermaga-vm`
1. Ensure required user directories exist:
   ```bash
   ssh dermaga-vm "mkdir -p ~/.local/bin ~/.config/systemd/user ~/.local/share/dermaga"
   ```
2. Copy the binary to `~/.local/bin/dermaga`:
   ```bash
   scp bin/dermaga-linux-amd64 dermaga-vm:~/.local/bin/dermaga
   ssh dermaga-vm "chmod +x ~/.local/bin/dermaga"
   ```
3. Create the systemd user service definition (`~/.config/systemd/user/dermaga.service`):
   ```ini
   [Unit]
   Description=Dermaga Host Agent
   After=network.target

   [Service]
   Type=simple
   ExecStart=%h/.local/bin/dermaga daemon
   Restart=always
   RestartSec=3s
   Environment=XDG_DATA_HOME=%h/.local/share
   Environment=XDG_CONFIG_HOME=%h/.config

   [Install]
   WantedBy=default.target
   ```
4. Enable and start the service:
   ```bash
   ssh dermaga-vm "systemctl --user daemon-reload && systemctl --user enable --now dermaga.service"
   ```

### 6.3 Atomic Binary Replacement (Avoiding "Text File Busy")
Linux kernels return `ETXTBSY` ("Text file busy") if `scp` attempts to write directly into an actively running binary executable. To update the running daemon safely without downtime:
```bash
# 1. Copy new binary to a temporary filename
scp bin/dermaga-linux-amd64 dermaga-vm:~/.local/bin/dermaga.new

# 2. Make executable, atomically replace via rename, and restart service
ssh dermaga-vm "chmod +x ~/.local/bin/dermaga.new && mv ~/.local/bin/dermaga.new ~/.local/bin/dermaga && systemctl --user restart dermaga.service"
```
The atomic `rename(2)` syscall updates the directory entry without mutating the open inode that the running daemon holds, and `systemctl --user restart` cleanly re-execs the new binary.

From 0.10.0 on there are two more ways, and this manual way keeps working (owner decision, M10):

- **Settings → Updates** in the panel (`UPD-1`–`UPD-3`, ARCHITECTURE §5.9): check, read the release notes, Update. The new version must answer within 60 s and keep running 15 s, otherwise the previous one comes back by itself.
- **Re-running the installer of the newer release** (`UPD-4`): it hands the verified binary to the installed dermaga's update job, with the same automatic restore. Installers on a server still running 0.9.0 or older replace and restart as before.

With any of the three, a version that changes the database schema first copies it to `~/.local/share/dermaga/dermaga.db.before-<version>` (checked with `integrity_check`, the newest 3 kept) and does not migrate without that copy.

**Going back to the previous version** (also after a manual replacement, once `dermaga.previous` exists; the panel's update and the installer keep it, a manual replacement should copy the old binary there first):
```bash
# keep the old binary when replacing by hand
ssh dermaga-vm "cp ~/.local/bin/dermaga ~/.local/bin/dermaga.previous"
# go back: swaps dermaga.previous in, restores dermaga.db.before-<current version> if the current
# version migrated (the older binary refuses a newer schema), starts it and waits until it answers
ssh dermaga-vm "~/.local/bin/dermaga update rollback"
```
Changes made between the update and the rollback are lost when the database copy is restored; the command says so. The current binary is kept as `dermaga.previous`, so running it a second time goes forward again, but only when the version you went back to also has `update rollback` (0.10.0 and later); from 0.9.0, go forward by replacing the binary as above. Every update the panel starts keeps the running binary as `dermaga.previous`, also one that was restored, so after a restored update `dermaga.previous` is the same version as the running one and `update rollback` says so.

`update rollback` to 0.9.0 (which has no `/api/health`) works from 0.10.0-rc.3: rc.1 waited for `/api/health`, judged 0.9.0 "did not start" after 60 s and went forward again (`dermaga-vm`, M10 rc.1 run; apps kept serving). The command reads the version of `dermaga.previous` first; only a version older than `v0.10.0-rc.1` may answer 404, any later or unreadable version must answer `/api/health`. With rc.1, go back to 0.9.0 by replacing the binary. `v0.10.0-rc.2` was tagged but not released (its release run failed on a test race).

**Testing updates on `dermaga-vm`** (never on a real server): `test/vm/release_source.sh up` serves a release list on the VM's loopback and sets the `DERMAGA_RELEASES_URL` drop-in (`doctor` warns while it is set); `publish TAG BINARY [tamper]` makes one release (a wrong SHA-256 with `tamper`); `hits` counts the requests dermaga made; `down` removes everything and restarts dermaga.

No installer re-run is needed for a new release: on start, the reconciler rewrites any dermaga-owned Traefik file that differs from what the new binary renders and restarts Traefik once (for example 0.7.0-rc.2 adds the internal `verify` entrypoint to `traefik.yml`). The next start finds the files current and does not restart Traefik. App route files written by an older version are rewritten by the domain watcher right after start, proven through Traefik, without a restart (0.7.0-rc.5 → 0.8.0-rc.1: 6001 requests at 50 req/s, 0 errors).

A Traefik restart is **not** free of errors: the listening sockets stay with systemd, but in the M8a run a restart under `oha` at 50 req/s cut 46 TLS handshakes (`tls handshake eof`) and served 5 requests with Traefik's default certificate before `acme.json` was loaded (`UnknownIssuer`), out of ~2000 (`tmp/evidence/M8/logs/vm-check-again.log`). Releases that change Traefik's static config or image therefore cost a short burst of failed requests. The M11 spike (ARCHITECTURE DEC-50) found where: connections that arrive while Traefik is down wait in the socket's queue, and the failures fall in the ~0.1 s after the new Traefik starts, before its first dynamic configuration is loaded; no static setting tried removes it. A new image is downloaded before the restart (from 1.0.0-rc.1), so the old Traefik serves during the download.

**Every release whose upgrade restarts Traefik says so in its `CHANGELOG.md` entry and in the upgrade notes below, with the impact measured in its VM upgrade run** (`oha` at 50 req/s; the upgrade script prints `Traefik restarted: yes|no`). Upgrade notes:

| Upgrade | Traefik restart | Measured under `oha` 50 req/s |
|---|---|---|
| 0.7.0-rc.5 → 0.8.0-rc.1 | no | 6001 × 200, 0 errors |
| 0.8.0-rc.1 → 0.8.0-rc.2 | no | 6001 × 200, 0 errors |
| 0.8.0-rc.2 → 0.8.0-rc.3 | no (`00-global.yml` and app routes rewritten with proof) | 6001 × 200, 0 errors |
| 0.8.0-rc.3 → 0.8.0-rc.4 | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.8.0-rc.4 → 0.8.0-rc.5 | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.8.0-rc.5 → 0.8.0-rc.6 | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.7.0 → 0.8.0 | no: no change to Traefik's static config, unit or image (`git diff v0.7.0 v0.8.0-rc.6` on `internal/quadlet/`, the static golden, the image pin and `reconciler.go`) | covered by the measured steps above, from 0.7.0-rc.5 |
| 0.8.0 → 0.9.0-rc.1 | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.9.0-rc.1 → 0.9.0-rc.2 | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.9.0-rc.2 → 0.9.0-rc.3 | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.8.0 → 0.9.0 | no: no change to Traefik's static config, unit or image | covered by the measured steps above (rc.1, rc.2, rc.3) |
| 0.9.0 → 0.10.0-rc.1 (binary replacement) | no (no file changed) | 6001 × 200, 0 errors (with basic auth on testapp) |
| 0.10.0-rc.1 → 0.9.0 → 0.10.0-rc.1 (manual rollback and forward, binary replacement) | no | 6001 × 200, 0 errors each way |
| 0.10.0-rc.1 → 0.10.0-rc.3 (panel, Settings → Updates, release from GitHub) | no | 7501 × 200, 0 errors |
| 0.10.0-rc.3 → 0.10.0-rc.1 → 0.10.0-rc.3 (`dermaga update rollback`, twice) | no | 7501 × 200, 0 errors each way |
| 0.10.0-rc.3 → 0.9.0 (`dermaga update rollback`), then 0.9.0 → 0.10.0-rc.3 (binary replacement) | no | 7501 × 200 and 6001 × 200, 0 errors |
| 0.10.0-rc.1 → 0.10.0-rc.3 (installer re-run, UPD-4), then the same installer again (nothing changed) | no | 10001 × 200, 0 errors each run |
| vps-setup.sh 1.2.5 → 0.10.0-rc.4 installed alongside (installer, M10b rehearsal; vps-setup's Traefik keeps serving) | no | 20 req/s to each of portfolio and Kapturae: 8401 × 200 each, 0 errors |
| Migration cutover to dermaga's Traefik (`docs/MIGRATING-FROM-VPS-SETUP.md` step 5, not an upgrade) | **yes, once** | 20 req/s per app: 23 of 901 failed per app, one gap of about 0.14 s (connections in flight cut; see the guide's table) |
| 0.10.0-rc.4 → 0.10.0-rc.5 (panel, Settings → Updates, release from GitHub, migrated server) | no | 20 req/s to each of portfolio and Kapturae: 3001 × 200 each, 0 errors |
| 0.10.0-rc.5 → 0.10.0-rc.6 (panel, Settings → Updates, release from GitHub, migrated server) | no | 20 req/s to each of portfolio and Kapturae: 3001 × 200 each, 0 errors |
| 0.9.0 → 0.10.0 | no: no change to Traefik's static config, unit or image since 0.9.0 | covered by the measured steps above (rc.1 to rc.6) |
| 0.10.0-rc.6 → 0.10.0 (panel, Settings → Updates, migrated server) | no | 20 req/s to each of portfolio and Kapturae: 3001 × 200 each, 0 errors |
| 0.10.0 → 1.0.0-rc.1 code (pre-tag build of the rc.1 tree, labelled dirty; binary replacement, then `setup_pebble.sh` switching the test CA to the drop-in) | **yes, once**: Traefik v3.7.19 → v3.7.20; dermaga pulled the image (about 11 s) while the old Traefik served, then restarted it | 20 req/s per app for 300 s: 5981 × 200 each; oha 20 errors each (19 `tls handshake eof`, 1 default certificate) from its workers reconnecting during the restart; new connections every 100 ms: 1 of 4028 failed (waited 0.87 s, then cut) |
| 1.0.0-rc.1 code (dirty tree) → 1.0.0-rc.2 (panel, Settings → Updates, release from GitHub) | no (same Traefik image and static config) | 20 req/s per app for 150 s: 3001 × 200 each, 0 errors; new connections every 100 ms: 1017 × 200 each, 0 errors |
| 1.0.0-rc.2 → 1.0.0-rc.3 (panel, Settings → Updates, release from GitHub) | no (same Traefik image and static config) | 20 req/s per app for 150 s: 3001 × 200 each, 0 errors; new connections every 100 ms: 1016 × 200 each, 0 errors |
| 0.10.0 → 1.0.0-rc.3 (installer re-run `UPD-4`, `REL-11`, migrated VM; Traefik v3.7.19 → v3.7.20) | **yes, once**: `v1.0.0-rc.3` pulled `v3.7.20` while `v3.7.19` served, then restarted Traefik once | 20 req/s per app for 180 s: 3570 × 200 each; oha 31 errors each (30 `tls handshake eof`, 1 default cert) during the restart; new connections every 100 ms: 1 of 1209 failed per app |
| 0.11.0-rc.1 → 0.11.0-rc.2 (installer re-run from `fresh`'s rc.1 install, `test/vm/m12_upgrade_check.sh`; no apps, so the load goes to the panel) | no (InvocationID unchanged) | panel at 50 req/s for 240 s: 11992 × 200, 9 × 502, 0 TLS or connection errors; new connections every 100 ms: 1940 × 200, 2 × 502. The 502s are the panel itself during dermaga's restart (about 0.2 s): the panel goes through the daemon, apps do not |
| 0.16.0 (`93626de`, SHA-256 verified) → clean `v0.16.0-14-g2f60f68` (binary replacement) | no (`InvocationID` unchanged: `2dc8c57378ee4bda84caf7fb792b84fe`) | `dermaga.db.before-v0.16.0-14-g2f60f68` created automatically; `01-panel.yml` updated live with `panel-compress` (excluding `text/event-stream`); all 6 containers stayed up (`testapp` 200, `umimaclean` 200). Slow 4G panel `/login`: first visit 523.6 KB / 4,146 ms → 205.6 KB / 2,601 ms (−60.7% bytes); repeat reload 522.8 KB / 3,986 ms → 15.5 KB / 1,094 ms (−97.0% bytes). SSE app & deploy logs verified uncompressed (`text/event-stream`, no `gzip`). |
| 0.17.1 → 0.18.0 code (`v0.17.1-54-g1152b17`, the panel's update job) | no (same container start time) | `testapp` and `umimaclean` at 15 new connections/s in all: 0 errors during the update. When the projects left `web` (measured with `v0.17.1-51-g627dc8c`, the same network code): 2 of 9,516 failed (one 502, one 503). `dermaga update rollback` and forward again: 1 of 2,115 failed (502) |
| 0.11.0-rc.2 → 0.12.0 code (binary swap on `dermaga-vm`, M13b smoke check) | no (`InvocationID` unchanged) | `testapp.dermaga.test/health` at ~10 req/s during swap: 60 × 200, 0 errors |

Traefik's log shows one warning per start, `Unable to use socket activation for entrypoint` with `"entryPointName":"verify"`. This is expected: `verify` (`:8099`, DEC-33) is internal and has no systemd socket, so Traefik binds it inside its container itself. Ports 80 and 443 stay socket-activated.

### 6.4 Operator Access & SSH Tunneling
The web panel listens exclusively on `127.0.0.1:7070` on the server (`SEC-2`). Access it securely from the workstation:
```bash
# Open an SSH port-forwarding tunnel
ssh -N -L 7070:127.0.0.1:7070 dermaga-vm

# In your browser, navigate to:
# http://127.0.0.1:7070
```

### 6.4.1 One-Time Secrets and Rollback
A rollback restores the target release's environment snapshot, including variables that were removed later. Remove one-time secrets (such as `ADMIN_INITIAL_PASSWORD`) only after the release that used them is no longer a rollback target, or redeploy after removing them.

### 6.5 Recovery Commands
If operator credentials or 2FA state need to be reset via the server shell:
```bash
# Set or reset admin password (revokes all active sessions)
# On a TTY, prompts interactively with hidden input and confirmation:
ssh -t dermaga-vm "~/.local/bin/dermaga admin set-password"

# Or non-interactively via piped stdin:
echo "secret-pass" | ssh dermaga-vm "~/.local/bin/dermaga admin set-password"

# Disable TOTP two-factor authentication
ssh dermaga-vm "~/.local/bin/dermaga admin totp disable"

# Verify daemon status and view connection instructions
ssh dermaga-vm "~/.local/bin/dermaga panel"
```

### 6.6 M1 Teardown
To completely tear down the M1 installation and remove all runtime state on `dermaga-vm`:
```bash
ssh dermaga-vm "systemctl --user stop dermaga.service && systemctl --user disable dermaga.service && rm -f ~/.config/systemd/user/dermaga.service && systemctl --user daemon-reload && rm -rf ~/.local/share/dermaga ~/.local/bin/dermaga"
```

### 6.7 Favicon and Brand Asset Generation (Development)
The web panel assets are generated directly from the canonical SVG logo (`ui/static/logo.svg`):
```bash
# Generate multi-size transparent PNG favicons and scalable SVG favicon
magick -background none ui/static/logo.svg -resize 32x32 -gravity center -extent 32x32 ui/static/favicon.png
magick -background none ui/static/logo.svg -resize 16x16 -gravity center -extent 16x16 ui/static/favicon-16x16.png
cp ui/static/logo.svg ui/static/favicon.svg
```



---

## 7. Milestone M3: Installing on the `fresh` Snapshot

From M3 on, the VM is set up by the installer itself, from the `fresh` snapshot.

1. Revert to `fresh` (ask the owner first), then make reboots restart the VM:
   ```bash
   virsh --connect qemu:///system snapshot-revert dermaga-vm fresh
   virt-xml --connect qemu:///system dermaga-vm --edit --events on_reboot=restart
   virsh --connect qemu:///system start dermaga-vm
   ```
   The snapshots were taken while running, so the revert restores a **running** domain whose live
   definition still has `on_reboot=destroy`; `virt-xml` changes only the persistent one
   (`virsh dumpxml --inactive`). A cold start applies it: `virsh shutdown dermaga-vm`, wait for
   `shut off`, `virsh start dermaga-vm`, then `virsh dumpxml dermaga-vm | grep on_reboot` shows
   `restart`. (Found 2026-11-26, `tmp/evidence/M7/logs/v062-vm-revert.log`.)
2. A release with `install.sh`, both binaries and `checksums.txt` must exist: the owner pushes a tag
   (`v0.3.0-rc.2` for M3b; `v0.3.0-rc` has no release) and `.github/workflows/release.yml`
   publishes it. CI runs the same `make release` on every push, so the tag only re-runs known steps.
   To rehearse the release job locally as root: `test/ci/simulate_release.sh .github/workflows/release.yml HEAD <tag>`.
3. Run the installer interactively as `debian` (it asks on the terminal):
   ```bash
   ssh -t dermaga-vm-init 'curl -fsSL https://github.com/r3p-dev/dermaga/releases/download/v0.3.0/install.sh | sudo bash'
   ```
   Enter accepts every default. When it waits, log in from a second terminal:
   `ssh -p 4222 -i ~/.ssh/dermaga-vm server@192.168.122.217`. Afterwards `ssh dermaga-vm` works and
   `dermaga-vm-init` (port 22, user `debian`) is refused.
4. Checks from the workstation: `test/vm/port_scan.sh` (during the install, but stop it before the installer
   starts fail2ban: every probe of 22/4222 is a connection without an SSH banner, which the `sshd` jail's
   aggressive mode counts, so a continuous scan bans the workstation from SSH within minutes and the ban also
   cuts the installer's open session; found in M12b. Afterwards `port_scan.sh --once`, as the last check of a
   run: the second ban lasts about 2 hours and a third in a day is `recidive`, a week. Never probe 22/4222 with
   raw TCP (`/dev/tcp`, `nc -z`) for the same reason), `test/vm/m3_check.sh
   access|state|running|control 192.168.122.217 4222 ~/.ssh/dermaga-vm`.
5. **Local ACME (Pebble) and test DNS for TLS tests** (DEC-44; tests never use Let's Encrypt):
   ```bash
   test/vm/setup_pebble.sh dermaga-vm up                     # idempotent; also run by test/vm/seed.sh
   test/vm/test_dns.sh dermaga-vm good app.dermaga.test      # or: wrong | failing | forget DOMAIN, replay, list
   ```
   `setup_pebble.sh up` runs three containers on network `web`: `pebble` (Pebble 2.10.3 with **real**
   HTTP-01 validation on port 80), `pebble-dns` (`pebble-challtestsrv`, Pebble's DNS) and `dermaga-test-dns`
   (`pebble-challtestsrv` published on the VM's loopback only, `127.0.0.1:8053`). The user drop-in
   `~/.config/systemd/user/dermaga.service.d/90-test-dns.conf` sets `DERMAGA_DNS_RESOLVER=127.0.0.1:8053`, so
   dermaga's DNS check asks `dermaga-test-dns`; the daemon logs it at start and `dermaga doctor` warns while it is
   set. `test_dns.sh` sets each test domain's case in both DNS servers: `good` (dermaga sees the VM's address,
   Pebble sees `169.254.1.2` = `host.containers.internal`, the only address that reaches the host's sockets from
   the rootless netns), `wrong` (no record: waiting for DNS) or `failing` (the DNS gate passes, Pebble gets the
   unreachable `192.0.2.1`: the challenge times out). The list is kept in `~/.config/dermaga-test/dns-records`
   and replayed by `setup_pebble.sh`.
   - Traefik's `le` resolver points to `https://pebble:14000/dir` through the same drop-in
     (`DERMAGA_ACME_CA=https://pebble:14000/dir`, Pebble's root in `~/.local/share/dermaga/traefik/acme-ca.pem`):
     dermaga renders `traefik.yml` with Pebble itself, keeps its marker and keeps managing Traefik (image updates,
     restarts), and `dermaga doctor` warns "acme ca" while it is set (DEC-44, changed in M11). Before M11 the script
     edited `traefik.yml` and removed dermaga's marker, so dermaga treated Traefik as foreign and never restarted it;
     the script removes such a file and dermaga renders it again.
   - A new Pebble container forgets every ACME account and Traefik does not register again by itself (orders
     fail with `accountDoesNotExist`). For each new Pebble container the script drops Traefik's `le` account
     from `acme.json` (certificates stay) and restarts Traefik once; that restart cut 51 of ~2000 requests in
     the M8a run (see §6.3). Containers are recreated only when missing or their config changed.
   - Each Pebble run has its own root; the roots are collected in
     `~/.local/share/dermaga/traefik/pebble-minica.pem` for `curl --cacert` (copy it with `scp`).
   - **After a VM boot**, Pebble's challenges can time out (`context deadline exceeded` in Traefik's log): the
     rootless network namespace was created before the VM had its address, so pasta runs in link-local mode
     (`podman unshare --rootless-netns ip -4 addr` shows `169.254.2.1` on `tap0`) and `169.254.1.2` reaches
     nothing. Stop every container of `server` (`systemctl --user stop traefik.service hook-relay.service` and every
     `app-*.service` that `podman ps` lists, `podman stop pebble pebble-dns dermaga-test-dns`), start them again, then `setup_pebble.sh up` (Pebble
     and `pebble-dns` keep their state in memory) and `systemctl --user restart traefik.service`. Only
     container-to-host traffic is affected; inbound 80/443 is socket-activated on the host (found in M12b,
     `tmp/evidence/M12/logs/m12b-vm-netns-restart.log`).
   - `PEBBLE_VALIDITY_SECONDS=300 test/vm/setup_pebble.sh` issues 5-minute certificates to see the TLS-4
     warning; run it again without the variable afterwards.

   **Teardown:** `test/vm/setup_pebble.sh dermaga-vm down` removes the three containers, the drop-in, `acme-ca.pem`
   and the record list and restarts dermaga, which renders `traefik.yml` for Let's Encrypt again (Traefik restarts
   once).

6. **From M12: the panel domain at install** (procedure written in M12a, corrected in M12b and M12c; run end to end
   with `v0.11.0-rc.1` and re-run with `v0.11.0-rc.2`, M12 EVIDENCE §M12c and §M12d). The installer checks the panel domain's A/AAAA records before
   any change, so a test domain needs a resolver while `install.sh` runs. `test/vm/install_dns.py` is a
   stdlib-only DNS responder (no packages on `fresh`): it answers A for the names given, an empty answer for
   AAAA and NXDOMAIN for the rest. The test-only keys `DNS_RESOLVER` and `ACME_CA` exist only in a `--config`
   file (they warn "for testing only" and end up in the `90-test-dns.conf` drop-in), so the driver passes
   `--config` to `install.sh` (`--install-args`; before M12b the driver ran a bare `sudo bash` and the keys
   could not reach the installer). The responder runs in the installer's own session and its `trap` stops it
   when the installer ends: afterwards `debian` can no longer log in to stop it, and `dermaga-test-dns`
   needs port 8053 for step 5.
   ```bash
   scp test/vm/install_dns.py dermaga-vm-init:
   ssh dermaga-vm-init 'python3 install_dns.py --self-test && printf "%s\n" DNS_RESOLVER=127.0.0.1:8053 ACME_CA=https://pebble:14000/dir >m12-test.conf'
   test/vm/drive_install.py --ssh dermaga-vm-init \
     --url https://github.com/r3p-dev/dermaga/releases/download/<tag>/install.sh \
     --log tmp/evidence/M12/logs/m12-fresh-install.log --password-file tmp/vm-admin-password \
     --domain panel.dermaga.test --install-args '--config /home/debian/m12-test.conf' \
     --login-args '-i ~/.ssh/dermaga-vm -o IdentitiesOnly=yes' \
     --prefix 'python3 install_dns.py --listen 127.0.0.1:8053 panel.dermaga.test=192.168.122.217 >/dev/null 2>&1 & dns=$!; trap "kill $dns" EXIT; sleep 1; '
   ```
   Then step 5 (`setup_pebble.sh up`, `test_dns.sh good panel.dermaga.test`) and
   `test/vm/m12_panel_check.sh public tmp/vm-admin-password panel.dermaga.test`. Its `gate` check needs a
   server without an admin password, which the installer never leaves behind; it runs on an upgraded server
   (M12b: an rc.6 install with no password yet).
   `test/vm/f2b_check.sh` checks this tree's fail2ban configuration (jail parsing, the panel filter on the
   journal, the recidive filter) against the installed one without root, before a release carries it.
   The installer turns on unattended upgrades with an automatic reboot at 04:00 UTC (logins are refused from
   03:55): plan long VM runs around it.

**Recovery if SSH is lost:** the old login stays open until the new one is proven (`LOCK-1`–`LOCK-5`).
If the VM still cannot be reached, use the libvirt console (`virsh --connect qemu:///system console
dermaga-vm` or virt-manager); `debian` has no password in the cloud image, so the practical recovery
is reverting to `fresh` (owner's approval).

**Teardown:** revert to `fresh` or `vps-setup` (owner's approval). On the workstation, remove the block
the laptop command added (between `# dermaga laptop access:` and `# end of dermaga laptop access`,
plus the `Host *` line after it) or restore `~/.ssh/config.dermaga-backup`.
