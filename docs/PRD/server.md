# Server: health, care and updates

dermaga keeps the server healthy on its own and tells the user in the panel when something needs them.

---

## 1. Dashboard (`DASH`)

- **DASH-1** Server overview: CPU, RAM (available, not free), swap, disk, uptime, pending security
  updates, reboot-required flag.
- **DASH-2** App cards: status (`RUN-1`), live release, last deployment, **current** CPU and memory
  (read when the page is open; no history in v1).
- **DASH-3** Warnings in one place: failing `doctor` checks, certificates about to expire (`TLS-4`),
  low disk (`DISK-3`), crashing apps (`RUN-2`).

## 2. Running apps (`RUN`)

- **RUN-1** Each app shows whether its live release is running, starting, restarting or stopped, with
  uptime and restart count.
- **RUN-2** A live release that exits is restarted automatically with backoff. Repeated restarts are
  shown as **crash loop** with the last log lines and a link to the full log.
- **RUN-3** **Restart** button: restarts the live release (brief interruption, stated in the
  confirmation). Use Redeploy for a zero-downtime restart.
- **RUN-4** **Stop** and **Start**: a stopped app stays stopped after a daemon restart and a reboot until
  the user starts it, which brings the same release back. Meanwhile visitors get an error page, tasks are
  skipped, a push is recorded as ignored with the reason, and no crash alert is sent.

## 3. Disk protection (`DISK`)

- **DISK-1** After every deploy and daily, dermaga removes what it no longer needs: images beyond the
  last 5 releases per app, build cache and dangling layers, build directories, mirrors of removed apps.
  It never removes the live or a rollback-able image, and never prunes named volumes (`VOL-5`).
- **DISK-2** Logs have limits: container and daemon logs (journald), build logs (last 20 deployments
  per app), Traefik access log rotated.
- **DISK-3** From 80 % disk usage the panel warns and sends one alert (`disk_high`), which ends below 75 %. From 85 %
  dermaga cleans up by itself, at most every 6 hours, without a second alert. The Server page shows what uses the space, measured
  on the filesystem holding Podman storage across five categories (each with size and reclaimable
  estimate): (1) Podman images, containers and build cache (`podman system df`); (2) old releases beyond
  retention; (3) Git mirrors and leftover build workspaces; (4) build logs and the dermaga database;
  (5) other space outside dermaga (total used minus known categories). Cleanup actions are explicit and
  safe (never deleting live or rollback releases, and excluding named volumes from reclaimable space and
  pruning, `VOL-5`). Above 95 % disk usage, new builds are refused with a
  clear message, while running apps keep serving.

## 4. Doctor (`DOC`)

- **DOC-1** One check in the panel (**Server**), what needs a look first and the checks that are fine behind one
  button, every failed check with a fix hint: lingering;
  subuids/subgids; sockets; Podman version ≥ the minimum dermaga supports; Traefik running and its
  file provider loaded without errors; `network-online.target` reaches active state in < 5 s (warning
  if it doesn't); DNS of every domain and of the panel domain; the panel domain's certificate;
  fail2ban's panel jail active; GitHub reachable and the App's key
  valid; clock synchronised; disk usage; free memory; a restart that a system update waits for; the firewall
  (`nftables`), fail2ban and the daily security updates of the system are on. **Settings → Automatic checks** says what
  dermaga watches by itself and how often, and can turn off watching the disk, certificates and a waiting restart.
- **DOC-2** Warnings (not failures): TOTP not enabled; a certificate failing to renew.

## 5. Updating dermaga (`UPD`)

- **UPD-1** **Settings → Updates** checks for a new release **only when the user clicks "Check for
  updates"** (`NFR-8`), and shows the version, the release notes and what will happen.
- **UPD-2** "Update" downloads the release for the server's architecture, **refuses it if its SHA-256
  checksum cannot be verified**, replaces dermaga atomically, applies any database migration, and
  restarts the daemon. Every app keeps serving during the update (`REL-11`).
- **UPD-3** If the new version fails to start, the previous version is restored automatically and the
  panel says so.
- **UPD-4** Running the installer of a newer release on an existing server updates it the same way
  (the fallback when the panel can't be reached).

## 6. Notifications (`NOTIF`)

- **NOTIF-1 In-app bell**: The top bar bell lists recent problems (failed deploys, crash loops / paused
  restarts, certificate renewal failures, DNS problems, disk from 80%, backup failures, and available
  updates) with unread state, mark-read, and an **All activity** link. `dns_problem` and
  `update_available` are bell-only events (no Email/Webhook switches).
- **NOTIF-2 Channels**: **Settings → Notifications** configures:
  - **Email**: SMTP host, port, optional username, password (encrypted at rest, never returned), From and To.
  - **Webhook**: HTTPS URL receiving JSON `POST` payloads (Slack, Discord, ntfy, webhook-based Telegram
    bots). The URL is a secret: encrypted at rest, never logged or included in Activity/error text; the API
    returns only `has_webhook` and `webhook_host`.
  - Includes **Send test** and **Save**.
- **NOTIF-3 Events**: Independent Email and Webhook switches for `deploy_failed` (includes last 20 log
  lines, masked per `SEC-9`), `app_crash`, `backup_failed`, `cert_renewal_failing` (14 days before expiry),
  `disk_high` (from 80%), `deploy_succeeded`, and `new_device_login`.
- **NOTIF-4 Safety & reliability**: Messages never contain secret values. Identical repeats are
  deduplicated/rate-limited. Deliveries run asynchronously with timeouts and never block deploys or HTTP
  requests. Delivery failures are recorded in Activity (without secrets or webhook URLs).
- **NOTIF-5 Webhook SSRF protection**: Webhook URLs MUST use `https://` only, be checked at save time and
  at dial time on the **actual resolved IP being connected to** (preventing DNS rebinding), block loopback,
  private, link-local, multicast, unspecified, CGNAT (`100.64.0.0/10`), IPv6 ULA (`fc00::/7`), and
  IPv4-mapped IPv6 equivalents (`::ffff:0:0/96`), never follow HTTP redirects, enforce a timeout, and cap
  the response body size.
