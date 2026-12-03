# Moving from vps-setup.sh to dermaga

This guide moves a server set up with `vps-setup.sh` (apps deployed with `vps deploy` or its GitHub
workflow, routed by Traefik labels) to dermaga on the same server. Your apps keep serving the whole time
except for a few short moments, measured below. You can go back at every step until the clean-up.

It was rehearsed on a test server with `vps-setup.sh` 1.2.5 and two real apps; the numbers are in
[Measured on the rehearsal](#measured-on-the-rehearsal).

**What changes:** dermaga builds each app on the server from its GitHub repository (with the app's
`Containerfile`) when you push, instead of GitHub Actions building an image and `vps` deploying it.
Domains, certificates, response headers, redirects, the firewall, fail2ban and the SSH setup carry over.

**Takes about** 30 minutes plus a few minutes per app (its first build runs on the server).

Commands marked **(server)** run in an SSH session as your server user (the `USER_NAME` from
`/etc/vps/vps.conf`), without `sudo` unless shown. Commands marked **(your repo)** happen in your app's
repository on GitHub or your laptop.

## 1. Before you start

1. **Check that each app fits dermaga.** dermaga runs one stateless container per app, built from a GitHub
   repository, listening on one HTTP port. An app moves if:
   - its `compose.yaml` has **one service with `vps.domain`** and that service keeps no data in a volume
     (data lives in an outside service);
   - its repository has a `Containerfile` or `Dockerfile` (the one your workflow builds);
   - it does not need other services of its `compose.yaml` (a database, a worker).

   **If any app does not fit, leave this server on vps-setup for now.** After the cutover vps-setup's
   Traefik is gone, and keeping an app on the bridge for good is not supported.
2. **Write down each app's settings** (server):
   ```bash
   vps list
   cat ~/apps/APP/current/compose.normalized.yaml   # port, health check, domains, headers, redirects
   cat ~/apps/APP/.env                              # its environment variables (secrets: keep them safe)
   ```
3. **Keep a copy** of what you would need to go back (server):
   ```bash
   mkdir -p ~/before-dermaga
   sudo cp -a /etc/vps ~/before-dermaga/
   sudo chown -R "$USER:" ~/before-dermaga
   cp "$(podman volume inspect traefik-acme --format '{{.Mountpoint}}')/acme.json" ~/before-dermaga/acme.json
   chmod -R go-rwx ~/before-dermaga
   ```

## 2. In your app repositories

Nothing changes yet. In step 6, when an app moves, you turn off its old deploy (your repo): in
`.github/workflows/cd.yml` (the file `vps workflow` generated) delete the file, or remove its `deploy` job,
and push. Keep the `Containerfile`: dermaga builds it. After the last app has moved, delete the repository's
`VPS_*` secrets and the `production` environment if nothing else uses them.

Do not turn it off earlier: until the app has moved, a push must still reach the old setup.

## 3. Install dermaga next to vps-setup

1. **Stop vps-setup's weekly image clean-up first** (server). It deletes images that no running container
   uses, which would include the previous releases dermaga keeps for rollbacks:
   ```bash
   systemctl --user disable --now vps-prune.timer
   ```
2. **Run the installer** (server), the same way as on a new server:
   ```bash
   curl -fsSL https://github.com/r3p-dev/dermaga/releases/latest/download/install.sh | sudo bash
   ```
   Keep your SSH port and user when it asks. It replaces vps-setup's firewall, fail2ban, SSH and kernel
   settings with its own (the same guarantees), says `removed the old firewall table inet vps_filter`,
   and asks you to log in from a new terminal before it closes the old way in. Your apps keep serving: the
   installer does not touch Traefik or the app containers.
3. At the end its health check shows a warning you can expect at this point:
   `[WARN] traefik owner  not written by dermaga, so left alone: traefik.container, …`. vps-setup's Traefik
   keeps serving until the cutover.
4. Run the laptop command the installer printed, open the panel, and do the first-run setup (admin
   password, two-factor authentication). In **Settings → GitHub** set the hook domain (a name such as
   `hooks.example.com` with an A record to this server), then **Connect GitHub** and install the GitHub App
   on the repositories of the apps you move. The hook domain's certificate is issued after the cutover.

## 4. Prepare the cutover

1. dermaga downloads its Traefik image in the background after the install (about a minute). Check that
   it is there (server); two `traefik` images are listed, one is dermaga's:
   ```bash
   podman image ls docker.io/library/traefik
   ```
2. Copy the certificates, so none has to be issued again (server):
   ```bash
   install -m 0600 "$(podman volume inspect traefik-acme --format '{{.Mountpoint}}')/acme.json" \
     ~/.local/share/dermaga/traefik/acme.json
   ```
3. Write the bridge (server). It turns the Traefik labels of your running apps into one route file for
   dermaga's Traefik, so the old containers keep serving after the cutover, with the same headers and
   redirects:
   ```bash
   dermaga migrate bridge
   ```
   It lists each route it carries over, for example `portfolio-web: Host(\`example.com\`)`.

## 5. Cutover

One Traefik restart moves your server from vps-setup's Traefik to dermaga's. **Do it in a quiet hour:** the
restart drops the connections in flight at that moment (about 0.14 s, measured below), so a visitor right then
may see one failed request. The other steps cause no interruption. In an SSH session (server):

```bash
mkdir -m 0700 ~/vps-setup-moved-aside
mv ~/.config/containers/systemd/traefik.container ~/.config/containers/systemd/traefik-acme.volume \
   ~/.config/systemd/user/traefik-http.socket ~/.config/systemd/user/traefik-https.socket \
   ~/vps-setup-moved-aside/
systemctl --user restart dermaga
```

dermaga writes its own Traefik unit and sockets and restarts Traefik. Check:

- each domain still answers in a browser;
- `dermaga doctor` now shows `[OK  ] traefik owner`.

If something is wrong, go back: [Back to vps-setup](#back-to-vps-setup-everything).

## 6. Move the apps, one at a time

For each app, in the panel: **New app**, pick its repository and branch; the wizard suggests the
`Containerfile` and the port. Fill in what you wrote down in step 1:

| vps-setup (`compose.yaml`, `~/apps/APP/.env`) | dermaga (New app, then the app's tabs) |
| --- | --- |
| `vps.port` | Port |
| `healthcheck` | Health check: the HTTP path it requests (for example `/robots.txt`), or none |
| `~/apps/APP/.env` and `environment:` | Environment variables (secrets are encrypted) |
| `vps.domain` (first one) | Domain; more domains: **Domains** tab as aliases |
| `vps.redirect` | **Domains** tab, role *redirect* |
| `vps.headers.NAME` | **Headers & Middleware** tab: own headers (the list starts from the server defaults), change NAME |
| `mem_limit`, `cpus`, `pids_limit` (defaults 512m, 1, 512) | App settings: limits |

**An app without `vps.headers.*` or `vps.redirect`**: create it with its real domain. Its first deploy builds
the image on the server and starts it; as soon as dermaga's route is live, it serves the domain instead of
the bridge (both serve during the switch).

**An app with `vps.headers.*` or `vps.redirect`**: create it with a temporary domain (for example
`new.example.com`, with an A record to this server), set its headers and redirect domains, check it on the
temporary domain, then in the **Domains** tab replace the temporary domain with the real one. Until then the
old container serves the real domain with its own headers. Afterwards delete the temporary domain's DNS record.

Then, for that app:

1. Turn off its old deploy in your repo (step 2).
2. Remove the old container and refresh the bridge (server):
   ```bash
   vps remove APP --yes          # keeps ~/apps/APP (its .env); `vps remove-data APP` deletes it later
   dermaga migrate bridge
   ```
   When the last old app is gone, `dermaga migrate bridge` removes its file.

To undo one app before its `vps remove`: [Back to the old container for one app](#back-to-the-old-container-for-one-app).

## 7. Clean up vps-setup

Only when every app runs in dermaga. After this step there is no way back to vps-setup.

1. Remove vps-setup's Traefik and app files (server):
   ```bash
   dermaga migrate bridge                       # says there is nothing to bridge
   rm -rf ~/vps-setup-moved-aside ~/.config/traefik
   podman volume rm traefik-acme
   systemctl --user disable --now podman-auto-update.timer
   rm -f ~/.config/systemd/user/vps-prune.service ~/.config/systemd/user/vps-prune.timer
   systemctl --user daemon-reload
   ```
   Keep `~/apps` until you no longer need the old `.env` files, then `rm -rf ~/apps`.
2. Remove the Traefik images no container uses any more, such as vps-setup's (server). The image dermaga's
   running Traefik uses is kept; if Traefik is not running, nothing is removed:
   ```bash
   keep=$(podman inspect traefik --format '{{.Image}}')
   [ -n "$keep" ] && podman image ls --no-trunc --format '{{.ID}}' docker.io/library/traefik | sed 's/^sha256://' |
     grep -v "$keep" | while read -r id; do podman untag "$id" && podman image rm "$id"; done
   podman image ls docker.io/library/traefik        # one image left: dermaga's
   ```
   `untag` drops the image's names first, because podman removes an image with two names only when forced,
   and forcing would also remove containers that use it; an image a container still uses stays. Do not use
   `podman image prune -a`: it would also remove the images dermaga keeps for rolling an app back.
3. Remove vps-setup's system files (server); dermaga's installer wrote its own for each of them:
   ```bash
   sudo rm -f /etc/ssh/sshd_config.d/00-vps-hardening.conf /etc/fail2ban/jail.d/90-vps.local \
     /etc/fail2ban/fail2ban.d/90-vps.local /etc/sysctl.d/90-vps.conf /etc/sysctl.d/91-vps-swap.conf \
     /etc/apt/apt.conf.d/52vps-unattended-upgrades /etc/needrestart/conf.d/90-vps.conf \
     /etc/systemd/journald.conf.d/90-vps.conf /etc/systemd/coredump.conf.d/90-vps.conf \
     /etc/systemd/system/user@.service.d/90-vps-delegate.conf /etc/modules-load.d/90-vps-bbr.conf \
     /etc/modprobe.d/90-vps-blacklist.conf /etc/cloud/cloud.cfg.d/99-vps-hostname.cfg \
     /etc/systemd/system/ssh.socket.d/90-vps-port.conf
   sudo rm -rf /etc/vps /usr/local/bin/vps /usr/local/bin/podlet
   sudo sshd -t && sudo systemctl reload ssh
   sudo systemctl restart fail2ban
   ```
   Some of these files may not exist on your server; that is fine.
4. **Last, sudo**: vps-setup may have allowed `sudo` without a password (`/etc/sudoers.d/90-vps-user`),
   which overrides the password the dermaga installer set. First prove that sudo with your password works,
   in this session, then remove the file:
   ```bash
   sudo -k; sudo true                          # asks for the password you chose during the install
   sudo rm /etc/sudoers.d/90-vps-user
   sudo -k; sudo -n true || echo "sudo now asks for your password"
   ```
   If the first command does not accept your password, stop and set one first: `sudo passwd YOUR_USER`.
5. Reboot (`sudo reboot`), then run `dermaga doctor`: every check OK.

## Going back

### Back to the old container for one app

Before you ran `vps remove` for that app: in the panel, delete the app (its **Danger zone** tab). dermaga
removes its route first and stops its container about 10 seconds later, so the bridge serves the old
container again without a gap. Create the app again to go forward.

### Back to vps-setup, everything

Until step 7 (server):

```bash
systemctl is-active network-online.target || sudo systemctl start network-online.target
mv ~/vps-setup-moved-aside/traefik.container ~/vps-setup-moved-aside/traefik-acme.volume \
   ~/.config/containers/systemd/
mv ~/vps-setup-moved-aside/traefik-http.socket ~/vps-setup-moved-aside/traefik-https.socket \
   ~/.config/systemd/user/
rmdir ~/vps-setup-moved-aside
systemctl --user daemon-reload
systemctl --user restart traefik
```

vps-setup's Traefik serves every app whose old container still runs. (Its unit waits for
`network-online.target`; without the first line a restart can take 90 s.) Apps you already removed with
`vps remove` need `vps deploy` again. dermaga keeps running next to it and serves nothing; `dermaga doctor`
shows the `traefik owner` warning again. To go forward again, repeat step 5.

## Measured on the rehearsal

Test server `dermaga-vm` (2 vCPU, 4 GB) on 2026-12-03, `vps-setup.sh` 1.2.5, dermaga `v0.10.0-rc.4`, with two
real apps (an Astro site and a SvelteKit app with its own `Permissions-Policy`). Load during every step:
20 requests per second to each app over HTTPS, plus one request every 100 ms to see the length of a gap.

| Step | Each app | Traefik restarted |
| --- | --- | --- |
| 3. Installer next to vps-setup | 8401 of 8401 answered | no |
| 5. Cutover | one gap of about 0.14 s: 23 of 901 requests failed (connections cut by the restart, and 3 handshakes answered with Traefik's default certificate before it had loaded `acme.json`) | **yes, once** |
| 6. Move an app with its real domain (first build 157 s) | 18001 of 18001 answered | no |
| 6. Move an app through a temporary domain (build 142 s, headers, then the domain) | 18001 and 1201 of 1201 answered | no |
| 6. `vps remove` and `dermaga migrate bridge` | all answered | no |
| 7. Clean-up (SSH reload, fail2ban restart) | all answered | no |
| Back to vps-setup, everything | one gap of about 0.4 s: 36 of 1001 failed (cut connections, then 404 for a moment while vps-setup's Traefik found the containers) | yes |
| Forward again after that | one gap of about 0.3 s: 59 of 901 failed | yes |
| Reboot after the clean-up | apps, Traefik and dermaga came back by themselves; headers as before the move | — |

**Downtime per app: the cutover's one Traefik restart, about 0.14 s.** Moving each app and the clean-up
caused none. Certificates were reused (same serial numbers before and after), and every app's response
headers were identical to vps-setup's before and after each step.

Going back for one app was measured with `v0.10.0-rc.4`, which stopped the app's container before removing
its route: 6 of 1201 requests failed during about 3 s. `v0.10.0-rc.5` removes the route first.

## What dermaga does differently

- Pushes to the app's branch deploy it (GitHub App webhook); the workflow and the `VPS_*` secrets are not
  needed.
- Every release starts next to the live one and gets traffic only after its health check passes; a
  failed release never replaces a working one. Rollback is a button in the panel.
- Updating dermaga is in **Settings → Updates**; Traefik is part of dermaga (`dermaga doctor` checks it).
