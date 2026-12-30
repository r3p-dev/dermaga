# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [0.18.0] - 2026-12-30

A new design for the whole panel, a network of its own for every project, and stop, rename and shared variables.

### Upgrade notes (`0.17.1 → 0.18.0`)

- **Database migrations `0020`–`0024`:** new columns, tables and indexes only. The update keeps a copy of the database first.
- **No restart:** apps, databases and Traefik keep running. The panel itself was back after 16 seconds in our test, and no
  request to the apps failed during the update. Plan about 15 minutes until every project has its own network, and do not
  restart the server in that time.
- **Every project gets its own network.** Until now every app and database on the server could reach every other one.
  After the update, databases and internal-only apps are closed to other projects. dermaga does this by itself, without
  a restart and without a build:
  1. Everything joins the network of its project and also stays in the shared one.
  2. When the update has succeeded, dermaga looks for connections between projects: in variables and start commands,
     and for ten minutes in the open connections.
  3. Then the projects leave the shared network one at a time. In the moment that a part leaves (about 0.1 s for a
     public app), a request can fail with a 502. When a database leaves, connections that are open to it are cut once:
     a request that uses the database at that moment can fail, for example with a 503 from the app, and the app connects
     again. In our test 2 of 9,516 requests failed, one of each kind.
  4. If the server restarts while a project is leaving, that project can go back into the shared network. dermaga tries
     again by itself, about ten minutes after the start.
- **Public apps of different projects can still reach each other directly**, because Traefik needs all of them in one
  network. Such a connection does not go through Traefik, so basic auth in Traefik does not stop it. Make an app that
  others must not reach internal-only, and give an app with something to protect its own sign-in.
- **A project that uses a part of another project stays as it is.** Its page names both sides. Move the parts into one
  project or remove the connection, wait a minute, and choose **Try again**. Until then the names that its parts had
  before the update cannot be used in other projects.
- **A rare connection can be missed.** An address inside an image that is used less often than every ten minutes, such as
  by a nightly task, may not be seen. That connection stops working after the update. To undo it, move both parts into
  the same project (Advanced → Stop, move or delete), or go back with `dermaga update rollback`.
- **Going back:** `~/.local/bin/dermaga update rollback` first puts everything back in the shared network. When that
  fails, it stops and the version stays. It also restores the copy of the database from before the update, so what you
  changed since then is undone:
  - An app that got a new name, also one that 0.17.1 does not allow because another project has it, has its old name
    again. An app that was moved is in its old project again. Both run the version from before the update.
  - An app that got a new version after the update starts its old version again. In our test it did not answer for about
    2 seconds. Other apps keep running; 1 of 2,115 requests failed while we went back and forward again.
  - A scheduled task that was added after the update stays on the server as a timer and fails each time it is due,
    without any effect. Remove it with `systemctl --user disable --now dg-job-<id>.timer`.
  - An app that was added after the update is removed. A database that was added keeps running and keeps its files, but
    the panel no longer shows it.
- **Do not replace the program file by hand to go back to 0.17.1.** It refuses the newer database and does not start: the
  panel is offline, and no version, backup or scheduled task starts. The apps and databases keep running. Put 0.18.0 back
  at `~/.local/bin/dermaga`, start it with `systemctl --user restart dermaga`, and use `dermaga update rollback`.

### Added

- **A network for each project:** the parts of a project find each other by name, and other projects cannot reach its
  databases and internal-only apps (`NET-1`). Public apps are the exception, see the upgrade notes. The health
  checks say so when a network is not closed.
- **Two projects can use the same name:** a name such as `web` is now unique in its project, not on the whole server.
- **Home (`/`):** the title says the news about every app; a stopped app shows what happened, whether visitors notice
  and "Start it again"; then the websites, the latest changes and what is worth doing. Without an app it shows the first
  steps.
- **Projects (`/projects`):** the list has its own page with paging. A project has the pages Parts, Shared variables and
  Settings, and "Update all apps" starts a new version of each app after a confirmation that names them.
- **Shared variables of a project** in the panel: values stay hidden, copying is recorded in Activity, and a change made
  in another tab is never overwritten.
- **Notification bell** with unread, solved and offline states.
- **`/two-factor`:** guided setup of two-step sign-in. Within 10 minutes of signing in, the QR code shows without asking
  for the password again.
- **Add app (`/apps/new`):** one page with three steps for code from GitHub, a ready-made app and a database.
- **Stop and start an app:** a stopped app stays stopped after a restart of dermaga or the server; pushes and scheduled
  tasks are skipped with a reason (`RUN-4`).
- **Rename an app**, and say what it does; its old address inside the project keeps working. When the copy with the
  new name does not start, the app gets its old name back (`APP-17`).
- **Start a fresh copy** of the version that is online, without a build.
- **Steps of a version** with their times, who sent it, and the time of every log line.
- **Filters** on Deployments (project, result, period) and on the versions of an app, and a period for the app log.
- **Domains** has filters for project and status, and shows the panel's own address. A path can be set per address, and
  an address that waits for its provider is checked every 30 seconds while the page is open.
- **Change a database password:** the database and its connected apps get it together, or keep the old one.
- **Database settings:** memory for caching, connections at once, another image, and a port on the server itself for an
  SSH tunnel. When the database does not start with them, the old ones come back.
- **Put the old data back** after a file was brought in, and **Download raw files**.
- **Is my data safe?** The database page says so only when the last backup went well, is on another place and is not
  late; otherwise it says what is wrong. The log says how many slow questions and errors there were.
- **Server** says in its title whether the server is healthy, shows what needs a look first and keeps the checks that are
  fine behind one button. "Clean up old versions" says how much it frees before it starts. New checks: memory, a waiting
  restart, the firewall, fail2ban and security updates. Traefik can be restarted from the technical details.
- **Activity** tells every event in a plain sentence, filters by person, project and period, and downloads the filtered
  rows as a table.
- **Alerts** page: where alerts go (email, chat app) and which ones, with a test for each.
- **Automatic checks** page: what dermaga watches and how often. The alert about the disk comes at 80 % use (was
  85 %), and from 85 % dermaga now cleans up at once.
- **View blocked** lists the addresses that sign-in protection blocks, and until when. Signed-in devices show their IP
  address.
- **GitHub** shows which app uses each repository, and why the last push changed nothing.
- **Website pictures:** Home and the app page show the picture that a website itself has for sharing (`og:image`), and the
  coloured tile when it has none. dermaga gets it after a new version and once a day; a website that does not answer
  keeps its last picture. The browser never leaves the panel.
- **Project colour**, and a description for apps and kept folders.
- The health check's wait between tries and time per try can be set.

### Changed

- **Move an app** now brings it into the other project's network. The dialog names the connections it loses. When its
  copy does not start there, everything goes back.
- A database or a variable reference of another project can no longer be connected; the panel says why.
- New look: Figtree, larger text (nothing under 14 px), new colours in light and dark, 44 px buttons.
- Navigation: a sidebar on a desktop, an icon rail on a tablet, a bottom bar on a phone. The server overview moved from
  `/` to `/server`.
- The app pages follow the new design: Overview says whether everything is OK and what to do, Advanced has the pages How
  it runs, Visitor protection, and Stop, move or delete. Addresses in the browser are the same as before.
- Values of variables and database passwords are never shown again after saving; they can be copied, which Activity
  records. The routes that showed them are gone.
- Settings has new names: Password & security, Signed-in devices, New app defaults, Automatic checks. The health checks
  moved from Settings to Server.
- An app counts as crashing after 3 restarts in 10 minutes (was 5 minutes).
- **Delete database** also deletes its data, unless "Keep the files on this server" is chosen.
- The reminder for two-step sign-in is on Home only.
- Sign-in no longer says whether the password or the code was wrong.

### Fixed

- Switches such as "Deploy on push" had no visible colour or handle.
- Links in deployment and health notifications open existing pages.
- A scheduled task that was missed while the server was off runs after the restart. Before, it was lost when its timer
  was faster than dermaga. A scheduled task or backup is also never asked for twice when the answer is late.
- Sizes, usage and digests are read right when Podman also prints a warning; before, sizes could show as 0.

## [0.17.1] - 2026-12-26

### Added

- **Scheduled database backups:** per-database systemd user timers (`dg-backup-<db-id>.timer/.service`, `Persistent=true`)
  supporting daily or every-N-hours schedules, `dermaga backup run <db-id>` over `daemon.sock`, and lock sharing with
  manual dumps (`409` while running).
- **Streaming `pg_dump -Fc` backups:** fan-out streaming with SHA-256 and byte count without buffering the whole dump in
  memory (verified on a 491 MB dump with only +1.5 MB RSS growth and zero `VmHWM` increase). Records `format` and
  `encryption` (`none`) so client-side encryption can be added later without breaking restore of older backups.
  Documented that `pg_dump` is single-database (roles/cluster-wide objects are not included; restore goes into a
  dermaga-managed database).
- **S3-compatible stdlib SigV4 client (`internal/s3`):** zero new dependencies; supports AWS, Cloudflare R2 (`region:
  auto`), Backblaze B2, and MinIO with path-style URLs, optional SSE-S3 (`AES256`), 8 MiB streaming multipart uploads
  with `AbortMultipartUpload` on any failure, official AWS SigV4 vector tests, and `Test connection` warning when an
  anonymous GET succeeds (public bucket). Credentials are encrypted at rest with AES-256-GCM and never returned by the
  API or logged.
- **Retention per destination:** runs only after that destination succeeded. S3 keeps the newest `keep_count`
  dermaga-created backups under the configured prefix; **"This server"** uses one rule (`local_keep_days`, default 3)
  and is included in disk breakdown and doctor checks.
- **Restore & Download from backup:** restores local or S3 backups through the single-transaction restore path
  (pre-restore dump + typed database name confirmation + audit). S3 restores verify free disk space (`dump size × 2`)
  before streaming to a staging file that is always removed on success and failure.
- **Failures are loud & Doctor check:** failed runs record `backup_failed` in Activity (ready for v0.18 notifications)
  and show reason + Retry in the UI. `doctor` warns when an enabled schedule has no successful backup yet or its last
  successful backup is older than `2 × interval`.
- **Database Backups tab (`ui/`):** built in the current UI style aligned with `Database-Backups.dc.html` (Scheduled
  backups card, off-server warning banner, Destinations card, paginated table, typed-confirm Restore dialog, and
  Playwright e2e in `ui/e2e/backups.test.ts`).
- **Append-only migration (`0015_v0171_backups.sql`):** adds `backup_destinations` (seeded `bdest_local`),
  `database_backup_schedules`, `database_backup_runs`, and `database_backup_targets`.

### Fixed

- **`DeleteVolume` test:** added fake-host test verifying `remove .volume` → `stop` → `daemon-reload` → `reset-failed` →
  `podman volume rm -f`, and that recreating the same name starts the volume unit again.
- **Release command timeout cap:** pass `--time=0` to `podman rm -f` after `RunInterruptible` already gave SIGTERM
  grace, and document `timeout + up to 10s to stop`.
- **LLMNR verification:** proven on `dermaga-vm` (`ss -lnup | grep 5355` empty, `resolvectl status` shows `-LLMNR`,
  idempotent on rerun).

## [0.17.0] - 2026-12-25

### Upgrade notes (`0.16.0 → 0.17.0`)

- **Database migration (`0014_v017_logs_and_release_cmd.sql`):** append-only `ADD COLUMN` migration adding
  `apps.release_command` (nullable) and `deployments.startup_logs` (`''` for existing rows). No table rebuilds.
- **Panel route compression:** `01-panel.yml` now includes `panel-compress` (excluding `text/event-stream` so live SSE
  logs keep streaming line by line). Static immutable assets under `/_app/immutable/*` return
  `Cache-Control: public, max-age=31536000, immutable`; `index.html` and other non-hashed files return `no-cache`.
  Whether rewriting `01-panel.yml` restarts Traefik will be recorded after the `v0.16.0 → v0.17.0` VM upgrade run.
- **Installer LLMNR drop-in:** new installs and re-runs write `/etc/systemd/resolved.conf.d/90-dermaga.conf` with
  `LLMNR=no` (idempotent, restarts `systemd-resolved` only when changed and active).
- **Panel chunking decision:** Vite chunk merging is not needed now; with `gzip` compression and immutable caching,
  the 43 requests on `/login` drop from 523.6 KB / 4,146 ms to 205.6 KB / 2,601 ms (first visit) and 15.5 KB /
  1,094 ms (repeat reload) on Slow 4G.

### Added

- **Failed-start & release-command logs:** on a failed start (before candidate cleanup) or a failed release command,
  dermaga captures up to 200 lines / 64 KiB (masked with the release secrets masker), stores them in
  `deployments.startup_logs`, exposes `GET /api/deployments/{id}`, and renders them on `/deployments/[id]`.
- **Create app without deploying (`skip_deploy`):** new apps can be created without starting an initial deploy (default
  on for image apps, off for GitHub apps). The app page shows **Not deployed yet** with a **Deploy** button that calls
  `POST /api/apps/{id}/deploy` (resolving an unpinned image digest on that first deploy).
- **Release command:** optional one-off command per app (no shell, same rules as start command, **no volumes mounted**)
  run with the new image, release env file, same network (`quadlet.EffectiveNetwork`), limits (`--memory`, `--cpus`,
  `--pids-limit`), and dermaga labels (`dermaga.managed=true`, `dermaga.app`, `dermaga.release`, `dermaga.kind`)
  before traffic switches (blue-green) or the old container stops (recreate). Default timeout 10 min with tagged-PGID
  termination and `podman rm -f`. Never runs on rollback.
- **Volume ready on attach:** attaching a volume writes the Quadlet `.volume` unit, runs `systemctl --user
daemon-reload`, and starts the volume service idempotently so files can be uploaded before the first deploy.

### Fixed

- **Internal-only create form:** `ServiceWizard` now offers **Internal only** and sends `internal_only: true`, while
  API errors surface server field validation reasons instead of only `"validation failed"`.
- **Non-JSON API errors:** `ui/src/lib/api.ts` safely handles non-JSON replies (e.g. Traefik `429` plain text or `502`
  HTML) without throwing `JSON.parse`.
- **Archive pre-check wording:** pre-check refusals in `UploadPanel` report that nothing was written; partial-write
  warnings remain for failures during extraction.
- **OPERATIONS.md `master.key` path:** corrected to `~/.config/dermaga/master.key`.
- **Installer LLMNR:** disables port 5355 via `/etc/systemd/resolved.conf.d/90-dermaga.conf` (`LLMNR=no`).

## [0.16.0] - 2026-12-22

Apps that only other services reach, start commands, read-only volumes and variable references, uploads into volumes,
Download volume, Restore dump and scheduled jobs, with append-only SQLite migrations `0011_m17_umimaclean.sql`,
`0012_m17_uploads_jobs.sql`, and `0013_m17_upload_sha256.sql`.

### Upgrade notes

- **Database migration (`0011_m17_umimaclean.sql`):** adds `apps.internal_only`, `app_volumes.read_only` (both `0` for
  existing rows) and the table `env_references`. `store.Open` writes a verified backup first.
- **Internal addresses:** every app and database answers to its name on network `web` from its next deploy or restart.
  An existing app or database whose name starts with `app-`, `db-`, `vol-` or `dg-`, or is `hook-relay`, `traefik` or
  `pebble`, gets no such address, and its overview says why.
- **Database migration (`0012_m17_uploads_jobs.sql`):** adds the tables `uploads`, `db_restores`, `jobs` and
  `job_runs`; existing rows are not touched.
- **Database migration (`0013_m17_upload_sha256.sql`):** adds `uploads.sha256` (`''` for existing rows) to expose the
  server-computed SHA-256 of completed uploads.
- **New folders:** `~/.local/share/dermaga/uploads/` (received bytes while an upload runs) and
  `~/.local/share/dermaga/pre-restore/` (the last pre-restore dump of each database), both 0700.

### Fixed (M17b)

- **Podman 5.4.2 job/restore termination:** `RunInterruptible` tags `podman exec` with `DERMAGA_EXEC_TOKEN` and signals
  its host process group from `podman unshare` (`TERM`, then `KILL` after 10 s), so timed-out jobs and restores stop
  even on Debian 13 Podman 5.4.2 (known limit: a command calling `setsid()` leaves the group).
- **Local pinned digest skip-pull:** `pullImageWithRetry` checks the local image digest first and skips `podman pull`
  when it matches, avoiding registry contact on redeploys.
- **Early missing-volume upload check:** `StartUpload` refuses with `409 Conflict` before accepting parts when the
  Podman volume does not exist yet.
- **Upload 4xx handling:** `UploadPanel` fails immediately on `400`/`401`/`403`/`404`/`413`/`507` replies instead of
  shrinking part sizes and retrying.

### Added

- **Internal address:** other containers on this server reach an app at `http://<name>:<port>` and a database at
  `<name>:5432`; the address stays the same across deploys, rollbacks and restarts.
- **Internal only:** an app can be created, or switched, without domains, route or certificate; it deploys by
  stopping the old release first. Switching a public app needs its name typed; switching back needs a domain.
- **Start command:** replaces the image's default command, typed as one line with quotes and backslashes; no shell runs.
  A rollback runs the release's own command.
- **Read-only volumes:** an attachment can be read-only inside the container.
- **Variable references:** a variable can take a database's host, port, user, password, database or URL, or another
  app's address, host or port, from the same project. It is filled in at each deploy, masked like a secret, shown only
  through Reveal, and the referenced service cannot be deleted while it is referred to.
- **Upload files** into an app's volume (API; the screens follow): a `.tar`, a `.tar.gz` or single files, in parts of at
  most 10 MiB with their SHA-256, resumed after a dropped connection or a reload, removed after 24 hours without a part.
  The archive is checked before anything is written; paths out of the folder, devices and outside hard links are refused.
  Each file is renamed into place, owned by the container's user. **Restart after upload** restarts the app once.
- **Download volume:** an app's volume as a `.tar.gz`, streamed; nothing is written on the server.
- **Restore dump:** a `.dump`, `.sql` or `.sql.gz` restored into a database in one transaction, after a dump of the
  current data that stays on the server as its pre-restore dump (the last one, deleted with the database).
- **Scheduled jobs:** commands run in an app's live container on a systemd calendar schedule or by **Run now**, with a
  time limit, no overlap, skipped runs recorded with their reason, the last 50 runs with masked output, and a run missed
  while the server was off made up once.

### Changed

- New apps and databases cannot be named `hook-relay`, `traefik`, `pebble`, or start with `app-`, `db-`, `vol-` or
  `dg-`: such a name would answer for one of dermaga's own containers.
- Every request to the panel and the daemon is limited to 1 MiB, except GitHub webhooks (25 MiB). The webhook relay no
  longer closes a connection after 25 MiB in total, so large uploads over one connection pass. Upload
  parts may have 10 MiB.

### Fixed

- **"database is locked" when deploying:** two changes written at the same moment (for example a deploy started while
  the audit log was written) failed with `SQLITE_BUSY` instead of waiting; a transaction now takes the write lock when
  it begins.

## [0.15.0] - 2026-12-18

Managed PostgreSQL databases (`DB-1`–`DB-9`), with append-only SQLite migration `0010_m16_databases.sql`.

### Upgrade notes

- **Database migration (`0010_m16_databases.sql`):** adds `databases` and `app_database_links`; no existing table
  changes. `store.Open` writes a verified backup to `~/.local/share/dermaga/dermaga.db.before-<version>` first.
- **Traefik restarted:** no (its unit, sockets and static configuration are unchanged).
- **Go apps with `lib/pq`:** `DATABASE_URL` has no `sslmode`, and the database speaks plain TCP on the server's internal
  network; set `PGSSLMODE=disable` on the app.

### Added

- **PostgreSQL 16 to 19, or your own image** such as PostGIS, pinned by digest. The container runs as `postgres` without
  capabilities, publishes no port, and gets its password as a file that `podman inspect` does not show.
- **Database pages:** overview, credentials with an audited reveal, extra variables, data volume, live logs, limits,
  start, stop, restart and delete (the data volume is kept unless you tick it).
- **Link to an app:** adds `DATABASE_URL` and the `PG*` variables at runtime, never to the build; your own variables win,
  and a rollback restores those of its release.
- **Download dump:** `pg_dump` streamed to the browser, with the `pg_restore` command beside it.
- **Check for new digest:** recreates the database on the same data and goes back to the old image if the new one does
  not become healthy.

### Changed

- Projects count databases as services.
- The redeploy and rollback dialogs of apps with volumes say `~5–10 s` of downtime instead of `~1–5 s`: measured with a
  new connection every 50 ms, requests failed for 5.7 s and 6.7 s. The 0.38 s of 0.14.0 was measured wrongly.

### Fixed

- **Image pulls:** a layer digest that contains `401`, `403`, `404` or `429` is no longer reported as a login, missing
  image or rate limit error, which also stopped the retries.
- **Image pulls on slow connections** may take 15 minutes instead of 5, and a timeout says so.
- **Slow registries:** inspecting an image or checking for a new digest no longer loses its answer after 15 s.
- **Saving variables never empties one:** if a stored value cannot be read, nothing is saved and the page says which one.
  Before, adding or deleting an app variable could silently replace the unreadable one with an empty value.
- **Old images are removed again:** since 0.14.0 every image counted as in use on a server with `hook-relay`, so images of
  old releases stayed on disk. The next deploy of each app removes them.
  When a cleanup has to keep images because it cannot check them, the daemon log says so and the Server page's health
  checks show an `image cleanup` warning until a cleanup succeeds.
- **Startup no longer waits for a missing image:** when the live image of an image app is missing at startup (removed
  by hand, or a pull that never finished), dermaga pulls it in the background, with the 15-minute limit, retries and
  the digest check, and then starts the app. Before, the startup waited for the app's own pull (about 3.5 minutes on
  a slow connection). A deploy or rollback started meanwhile cancels that pull. Known limit: at boot the app's unit
  downloads the image too, so it is downloaded twice; only one container runs.
- **Deleting an image app removes its image** when nothing else uses it.
- **New database or app pages** show their project in the breadcrumb at once, not only after a reload.
- **Refused updates** are recorded in Activity before the update shows as failed.
- **Volume size** of containers that do not run as root is no longer shown as `0 B`.
- **Long error messages** wrap inside dialogs.
- **Pinned image whose tag moved** is resolved by its digest instead of refused.
- **Own `.volume` units** are no longer reported as foreign files.
- **Logs:** values a release was started with stay masked after they change, also in a crash loop's last lines.
- **Log viewer:** the "Live" label is readable in the light theme.

## [0.14.0] - 2026-12-16

Public container image sources (`IMG-1`–`IMG-5`) and named Podman volumes (`VOL-1`–`VOL-7`) with
recreate deployments, automatic self-heal, and append-only SQLite migration `0009_m15_images_volumes.sql`.

### Upgrade notes

- **Database migration (`0009_m15_images_volumes.sql`):** adds `source_type` (`'github'` or `'image'`),
  `image_ref`, and `image_digest` to `apps` (with `BEFORE INSERT`/`BEFORE UPDATE` validation triggers),
  and creates `volumes` and `app_volumes` (`UNIQUE(volume_id)`, `ON DELETE RESTRICT` on `volumes`).
  Existing apps default to `'github'` with all rows preserved.
- **Database backup & rollback:** before applying `0009`, `store.Open` writes a verified `VACUUM INTO`
  backup at `~/.local/share/dermaga/dermaga.db.before-<version>`.
- **Traefik restarted:** no (Traefik unit, sockets, and static config are unchanged).

### Added

- **Image sources (`IMG-1`–`IMG-5`):** stdlib HTTPS-only OCI Distribution v2 client (`DEC-55`) with
  digest pinning on create, `Check for new digest` in **Advanced → Source**, digest-verified `podman pull`
  with retry/backoff, and `Image` badge on project cards.
- **Named volumes (`VOL-1`–`VOL-7`):** Quadlet `.volume` unit generator (`DefaultDependencies=false`)
  with `:U` container mounts (measured +40–85 ms on Podman 5.4.2), **Volumes** tab (create, attach to at
  most one app, detach, delete only when detached with typed confirmation `UI-6`, size display), and
  `Also delete attached volumes` (unchecked by default) in the app delete dialog.
- **Recreate strategy with self-heal:** volume apps pull/build before stopping the live container, keep
  the previous `.container` and env files until the new release is `active`, restart the previous release
  and restore its route on `start`/`probe`/`switch` failure or mid-recreate crash, and report `down` if
  self-heal itself fails. Disk usage and cleanup exclude named volumes (`VOL-5`).
- **Downtime & data notices:** Redeploy and Rollback dialogs for volume apps display measured downtime
  (`~1–5 s`) and state that volume data on disk is not rolled back.

### Fixed

- **Quadlet dry-run with volumes:** copy referenced `vol-*.volume` units into the temporary
  `QUADLET_UNIT_DIRS` directory during validation (found during VM proof 6a).
- **Image app settings (`PATCH /api/apps/{id}`):** skip Git `branch` validation when
  `source_type == "image"` (found during VM proof 6a).
- **Shared-image safety (`isImageInUse`):** fail safe on store/host errors, compare running container
  image IDs, and use `podman rmi --ignore` (without `-f`) so self-heal never removes an image shared
  with the restarted release (found during VM proof 6b).
- **E2E request synchronization:** wait for `PATCH`/`PUT` completion before reading captured requests
  in `push.test.ts` and `domains.test.ts` without loosening assertions.

## [0.13.0] - 2026-12-16

Projects with one hidden `production` environment per project (`PRJ-1`–`PRJ-6`), append-only SQLite
migration `0008_m14_projects.sql`, and faster local `doctor` health checks.

### Upgrade notes

- **Database migration (`0008_m14_projects.sql`):** creates `projects` and `environments`, seeds `Default`
  (`prj_default`) with its hidden `production` environment (`env_default`), adds `apps.environment_id`
  referencing `environments(id) ON DELETE RESTRICT`, backfills all existing apps into `Default`, and
  enforces non-null `environment_id` via `BEFORE INSERT` / `BEFORE UPDATE` triggers (preserving all
  existing `apps`, `deployments`, `env_versions`, `domains`, and `audit_logs` rows).
- **Database backup & rollback:** before applying `0008`, `store.Open` writes a verified `VACUUM INTO`
  backup at `~/.local/share/dermaga/dermaga.db.before-<version>`. Rolling back to `0.12.0` uses
  `dermaga update rollback`, which restores the previous binary and the matching pre-migration database
  backup.
- **Traefik restarted:** no (zero host, unit, or golden-file changes; moving an app between projects
  is database-only).

### Added

- **Projects (`PRJ-1`–`PRJ-6`):** `/` lists projects with service counts and server status;
  `/projects/[id]` shows service cards, rename, and delete (non-`Default`, empty only, typed
  confirmation `UI-6`); `/apps/new` preselects a project; `/apps/[id]/advanced` moves an app between
  projects under the app lock (`DEC-46`) without redeploying or changing domains/routes; sidebar,
  breadcrumbs, and `Cmd/Ctrl+K` include projects.
- **API:** `GET/POST /api/projects`, `GET/PATCH/DELETE /api/projects/{id}`, `POST /api/apps/{id}/move`,
  and optional `project_id` on `POST /api/apps`.

### Fixed

- **`doctor.RunLocal`:** lowered local command timeouts to 5 s, bounded `podman image exists` and
  `journalctl`, deduplicated `traefikLog` and `dermaga.service` `Environment` reads, and skipped
  `journalctl --user` when no user systemd bus is present.

## [0.12.0] - 2026-12-15

UI shell: new Dokploy-inspired information architecture built with Svelte 5 runes and `bits-ui` / shadcn-svelte
primitives, self-hosted Geist / Geist Mono fonts (`NFR-8`), and Settings sub-pages.

### Upgrade notes

- **Traefik restarted:** no (no change to Traefik's static config, unit, or image).
- Measured on `dermaga-vm` (`v0.11.0-rc.2` → pre-tag `0.12.0` binary swap per `docs/SETUP.md` §6.3): `testapp.dermaga.test/health` returned `60 × 200, 0 errors`; `traefik.service` `InvocationID` stayed unchanged (`9a04997273e94e36a5d843b993c919e3`).

### Added

- **New navigation shell (`UI-1`–`UI-8`)**: persistent left sidebar (`AppSidebar`) with full-width main content area (`max-width: none` next to the sidebar), Projects (`/`), `/deployments`, `/domains`, `/activity` (origin/app/time filters), `/server`, `/settings`, breadcrumb `TopBar`, and `Cmd/Ctrl+K` `CommandPalette` wired strictly to existing APIs.
- **Self-hosted Geist & Geist Mono fonts (`NFR-8`, `SEC-23`)**: bundled via `@fontsource-variable/geist` and `@fontsource-variable/geist-mono` (OFL-1.1) with zero external host requests and unchanged CSP.
- **Settings sub-pages**: `/settings` (`General`, including Panel domain `INST-13` with cert expiry and `LAP-3` SSH recovery tunnel), `/settings/security`, `/settings/sessions` (`ADM-5`), `/settings/github` (tunnel & webhook guidance), `/settings/defaults` (with per-app usage counts), `/settings/health`, and `/settings/updates` (confirm dialog, release/upgrade notes, live restart polling).
- **Service workspace (`/apps/[id]/*`) & New App (`/apps/new`)**: dedicated routes for Overview (live polling, Deploy on push), Deployments (trigger, failure message, rollback env-diff preview & push notice), Logs, Variables, Domains (cert status/DNS instructions, `Make primary`, `Also add www`, path prefix), Advanced (Security headers with default preview & `Turn all off`, Middleware with Basic Auth user/password generation, Build & run with `Watch paths`, Danger zone), and Wizard DNS check + build-time env warning.

### Changed

- Renamed `/system` to `/server` and `/audit-logs` to `/activity` across UI, backend links (`/server`), and docs.

### Removed

- Removed `/system` and `/audit-logs` client-side redirect pages (old paths now return 404).

## [0.11.0] - 2026-12-15

Install and access: the panel is public on its own domain, GitHub pushes arrive there too, failed panel logins
are banned, and the first-run setup is gone. Pre-releases rc.1 and rc.2 were tested on `dermaga-vm`; this
section sums them up.

### Added

- **Public panel on its own domain (`PNL-1`, `PNL-2`)**: the installer asks for the panel domain and checks its A/AAAA records before it changes anything; Traefik serves the panel over HTTPS with Let's Encrypt through the relay and `panel.sock`, with a strict CSP, the default security headers and a login rate limit. Before an admin password exists `panel.sock` accepts nothing.
- **One password at install (`INST-14`)** for `sudo` and the panel (at least 12 characters); a re-run keeps existing passwords.
- **Failed panel logins are banned (`HOST-8`)**: 10 failures in 10 minutes ban the address on 80 and 443 for an hour; spoofed `X-Real-Ip`/`X-Forwarded-For` change nothing; SSH stays open, and `recidive` counts only `sshd` bans, so a panel ban never reaches SSH.
- **Settings → Panel (`INST-13`, `GHA-9`)**: change the panel domain (DNS check, route proven through Traefik) and move GitHub's webhook there.
- **2FA reminder (`ADM-7`)** on every page until two-factor authentication is on.

### Changed

- **Connect GitHub needs only the panel domain (`GHA-9`)**; webhooks arrive at `https://<panel domain>/hooks/github-app` through `panel.sock`.
- **The panel domain is never an app domain (`PNL-1`, `APP-2`)**: refused everywhere a domain enters, by the installer before any change too; an existing app route on that name is taken out of Traefik.
- **Versions are 0.x again** (DEC-52): the six `1.0.0-rc.*` pre-releases are drafts now; 1.0.0 comes after the remaining milestones.
- Minimum admin password length 12; `dermaga panel` prints the panel address and the recovery tunnel.

### Removed

- **First-run setup** (`/setup`, the setup token and setup mode), **Settings → Hook Domain** and its API, the onboarding state and the "Setup incomplete" banner. Old rows stay in the database unread.

### Security

- **Go 1.27.5** (GO-2026-7038, GO-2026-7049, GO-2026-7051, GO-2026-7052).

### Fixed

- Everything listed under 0.11.0-rc.1 and 0.11.0-rc.2 below, among them: the `dermaga-panel` jail reads the user journal and matches its lines (rc.1 never banned), no root-owned folders in the server's home, the installer's `apt` lock wait and `sshd -T` case handling.

### Upgrade

- **From 0.11.0-rc.1 or rc.2**: re-run the installer of this release; the fail2ban fixes of rc.2 live in the installer. Traefik does not restart. Measured on `dermaga-vm` (rc.1 → rc.2 re-run, `oha` 50 req/s for 240 s): 11992 × 200, no TLS or connection error; the **panel** answered 502 for about 0.2 s while dermaga restarted onto the new binary (9 of 12001 requests, 2 of 1942 new connections), because the panel goes through the daemon; apps do not.
- **From 0.10.0**: Settings → Updates, or re-run the installer of this release, then open **Settings → Panel**, save the panel domain (the hook domain is suggested) and GitHub's webhook moves there. **Traefik restarts once**: the pinned image moves from v3.7.19 to v3.7.20, downloaded while the old Traefik serves (measured in M11 on the same step, `docs/SETUP.md` §6.3: about 30 TLS handshakes cut per app at 20 req/s). The relay restarts too, so webhooks and the panel are refused for a few seconds. No database migration.
- **From 1.0.0-rc.6** (only ever on the test VM): SemVer ranks it above 0.11.0, so Settings → Updates does not offer this release; replace the binary (`docs/SETUP.md` §6.3), then Settings → Panel as above. Traefik's static configuration and image are the same as rc.6; the relay restarts. This path was not run on a VM (known limit, `docs/evidence/M12/EVIDENCE.md`).

## [0.11.0-rc.2] - 2026-12-15

Second pre-release of M12: failed panel logins now really ban (they did not in rc.1), panel bans never reach
SSH, and the installer refuses an app's domain as the panel domain before it changes anything.

### Changed

- **Panel bans never reach SSH (`HOST-8`)**: fail2ban's `recidive` jail now counts only `sshd` bans; before, three panel bans in a day banned the address on every port, SSH included.
- **The installer refuses an app's domain as the panel domain before it changes anything** (a re-run on a server with apps); `dermaga install-state --domain` reports the owner read-only.

### Fixed

- **Browser tests wait for the page's data** (`/api/system`, `/api/server/status`, `/api/audit-logs`, `/api/auth/sessions`, `/api/settings/health`) instead of a fixed 5 s, so a slow CI runner no longer fails them; CI uploads `ui/test-results/` when the Browser job fails.
- **Failed panel logins now ban (`HOST-8`)**: in v0.11.0-rc.1 the `dermaga-panel` jail read no journal line (`journalflags` given as its own key, which fail2ban ignores; now `backend = systemd[journalflags=1]`) and its filter did not allow for the `<host> dermaga[<pid>]:` prefix fail2ban puts before the message.
- **The installer no longer leaves root-owned folders in the server home** (`~/.config/systemd/user/dermaga.service.d` in rc.1).
- **VM test tools**: `push_burst.sh` posts its HTTPS check to the panel domain; `setup_pebble.sh` compares the drop-in without comments and rewrites it only when a setting differs; `m12_push_check.sh`, `f2b_check.sh` (fail2ban config of this tree on the VM, without root) and `host_fingerprint.sh` added.

### Upgrade

- **From 0.11.0-rc.1: re-run the installer of this release** (`curl … install.sh | sudo bash`, it keeps the panel domain and passwords). The fail2ban fixes live in the installer; Settings → Updates replaces only the binary. The re-run restarts fail2ban, which clears its current bans.
- **Traefik does not restart**: no change to Traefik's static configuration, unit or image since 0.11.0-rc.1 (`git diff v0.11.0-rc.1` touches only the installer, `dermaga install-state` and the read-only domain lookup); the upgrade run on dermaga-vm is measured under `oha` 50 req/s and recorded in `docs/SETUP.md` §6.3.
- No database migration.

## [0.11.0-rc.1] - 2026-12-15

First pre-release of M12 (versions are 0.x again, DEC-52): the panel is public on its own domain, GitHub
pushes arrive there too, and the first-run setup is gone. The fresh-install run on the test VM waits for this
release (it installs from a published release).

### Added

- **Public panel on its own domain (`PNL-1`, `PNL-2`)**: the installer asks for the panel domain (`--domain`, or `PANEL_DOMAIN` with `--yes`) and checks its A/AAAA records before it changes anything. Traefik serves the panel over HTTPS with Let's Encrypt through the relay and `panel.sock`; the route (`01-panel.yml`) is written only after a verify router proves it, with a strict CSP, the default security headers and a login rate limit of 10 a minute. If the first certificate order fails, dermaga orders again every 15 minutes while no certificate exists.
- **One password at install (`INST-14`)**: the installer asks once (at least 12 characters) and sets it for `sudo` and the panel; with `--yes` it reads `PANEL_PASSWORD_FILE` and deletes the file. A re-run keeps existing passwords. Optional `ACME_EMAIL`.
- **Failed panel logins are banned (`HOST-8`)**: one journal line `dermaga: panel login failed from <ip>` (the address taken from Traefik; spoofed `X-Real-Ip`/`X-Forwarded-For` change nothing) feeds the installer's new fail2ban jail `dermaga-panel`: 10 failures in 10 minutes ban the address on 80 and 443 for an hour. SSH is not part of that jail.
- **Settings → Panel (`INST-13`, `GHA-9`)**: shows the panel domain, where GitHub sends pushes and the DNS record; changing the domain checks DNS, proves the new route through Traefik, starts the relay if needed and moves GitHub's webhook URL there. A server that still uses a hook domain sees it suggested; once GitHub accepts the new URL the hook domain's route is removed.
- **2FA reminder (`ADM-7`)**: a banner on every page until two-factor authentication is on, linking to Settings → Security.

### Changed

- **Webhooks arrive on `panel.sock`**: the relay forwards to `panel.sock` (was `hooks.sock`); `/hooks/github-app` answers on the panel domain and, until Settings → Panel moves it, on an existing hook domain.
- **Connect GitHub needs only the panel domain (`GHA-9`)**: the GitHub App's homepage, callback, setup and webhook URLs use `https://<panel domain>`; Connect starts from the panel domain (opened through the tunnel, the tab links there). An App created before shows the URLs to paste into its GitHub settings.
- **The panel domain is never an app domain (`PNL-1`, `APP-2`)**: the domain form, the API, app creation and the DNS check refuse it; an existing app route on that name is taken out of Traefik at start and listed in the startup summary and Activity. The installer and Settings → Panel refuse a panel domain an app serves.
- **Minimum admin password length is 12** in the installer, `dermaga admin set-password`, the recovery socket and Settings.
- **`dermaga panel`** prints the panel address and the tunnel for recovery.

### Removed

- **First-run setup**: the `/setup` page, the setup token and setup mode. Before an admin password exists the panel's public socket accepts no request; `dermaga admin set-password` sets it.
- **Settings → Hook Domain** and its API (`/api/settings/hook-domain*`), the onboarding state (`setup_state`) and the "Setup incomplete" banner. Old rows stay in the database unread.

### Security

- **Go 1.27.5**: builds use Go 1.27.5, which fixes GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052 in `encoding/json`, `net/http` and its HTTP/2 code (reachable from the panel's log streams).

### Fixed

- **Installer `apply_firewall` during `systemd daemon-reexec`**: `apply_firewall` now queries `systemctl show -p ActiveState --value nftables.service` and retries transient `Connection reset by peer` / bus errors up to 5 times instead of misclassifying an active `nftables.service` as inactive and skipping `reload`.
- **Installer `apt` / `unattended-upgrades` lock wait**: `install.sh` waits up to 15 minutes (status every 30 s) for `apt-daily.service`, `apt-daily-upgrade.service`, and `dpkg`/`apt` locks (not `unattended-upgrades.service`, which runs all the time on Debian) before `install_packages` and before `apply_firewall` / `close_old_access`, avoiding mid-install `libc6` `daemon-reexec` races on fresh VPS boots.
- **Disconnect GitHub keeps the public panel**: the relay that carries the panel is no longer stopped while a panel domain exists.
- **"This session" on the panel domain**: Sessions, "Sign out other sessions" and the GitHub connect state read the `__Host-` session cookie there.
- **Installer reads `sshd -T` in any letter case**: OpenSSH 10.6 prints keywords as written (`Port`, `PasswordAuthentication`), Debian 13's 10.0 in lower case; the port detection and the final SSH check now accept both instead of failing to read the current configuration.

### Upgrade

- **From 1.0.0-rc.6**: Settings → Updates does not offer 0.11.0-rc.1 (it is lower than 1.0.0-rc.6 under SemVer); replace the binary (`docs/SETUP.md` §6.3) or re-run the installer of this release. Then open **Settings → Panel**, save the panel domain (the hook domain is suggested), and GitHub's webhook moves there. Webhooks are refused for a few seconds while the relay restarts. No database migration; going back to rc.6 is the binary swap.

## [1.0.0-rc.6] - 2026-12-08

Sixth release candidate: `REL-6` target-commit duplicate check, `429` coalescing message, and `REL-5`/`REL-7` test tooling fixes.

### Fixed

- **Webhook burst & target-commit duplicate check (`APP-8`, `DEP-5`)**: `HasCurrentDeploymentOfCommit` now compares against the app's target commit (the newest in-flight `queued`/`building`/`starting`/`probing`/`switching` release if any, otherwise the `active` release), so a burst or revert back to an older live commit while a newer build is in flight is no longer ignored. `ignoredThrottle` now keys on commit SHA as well, and `429` responses state `"rate limit exceeded; latest push queued for coalescing"`.
- **VM harness (`test/vm`)**: `test_dns.sh` defaults `PEBBLE_GOOD_IP` to `169.254.1.2` (`host.containers.internal`, reachable from the `web` bridge), and `rel5_create.sh` sends the full settings payload on `PATCH /api/apps/{id}`.

### Upgrade

- **Traefik does not restart** (same image and static configuration as rc.1–rc.5). From a 1.0.0 or 0.10.0 pre-release: Settings → Updates; from `0.10.0`: re-run the installer of this release. No database migration.

## [1.0.0-rc.5] - 2026-12-08

Fifth release candidate: fresh-install directory & atomic-create fixes, continuous Traefik image pull retry, and `doctor` / harness improvements.

### Fixed

- **Fresh-install `POST /api/apps` 500 & disk check**: `config.EnsureDirs` at daemon start and `install.sh` now create all `paths.*` directories (including `MirrorsDir`, `BuildsDir`, and `EnvDir` with `0700` where secrets live), and `storageTargetPath()` falls back to the nearest existing parent directory for `df`.
- **Atomic app creation**: `handleCreateApp` rolls back DB rows (`apps`, `domains`, `env_versions`) and any external artifacts (`RemoveApp`) if `Enqueue` fails, returning `507 Insufficient Storage` for `ErrDiskFull` and `500` with a readable cause otherwise.
- **Continuous Traefik image pull retry & `doctor` diagnostics**: `StartTraefikPull` runs a single-flight retry loop (`5 s`, `15 s`, `45 s`, then every `5 min` until success or shutdown), persists the last pull error and next retry time, clears them on success, and wakes immediately on `dermaga reconcile`. `doctor` and the panel report `"Traefik image pull failed: <error>. Retrying at <time>; check outbound access to registry-1.docker.io:443 or run \`dermaga reconcile\`."`instead of a misleading`journalctl`hint or empty`still runs , not ...` text.
- **VM harness (`test/vm`)**: `rel_harness.sh` passes `--once` and allowed ports to `port_scan.sh`, and `rel5_create.sh` aborts on any non-2xx response before follow-up `PATCH` calls.

### Upgrade

- **Traefik does not restart** (same image and static configuration as rc.1–rc.4). From a 1.0.0 or 0.10.0 pre-release: Settings → Updates; from `0.10.0`: re-run the installer of this release. No database migration.

## [1.0.0-rc.4] - 2026-12-07

Fourth release candidate: M11c release verification scripts and Playwright worker isolation.

### Added (test environment)

- `test/vm/rel11_from_v0100.sh`, `test/vm/push_burst.sh`, and `test/vm/rel_harness.sh`: automated `REL-1`–`REL-11` and live `R1` push-burst verification scripts for `dermaga-vm`.

### Fixed

- **Dashboard loads apps independently of server status**: `listApps()` and `getServerStatus()` now run in parallel with separate loading/error states, so a slow `doctor` / `podman` check never blocks the app list.

### Changed (test/CI)

- Isolated Playwright E2E workers with per-worker ephemeral ports, temp XDG dirs, DBs, and `podman unshare rm -rf` teardown fallback (`ui/e2e/fixtures.ts`), eliminating cross-worker contention and `EACCES` cleanup errors.

### Upgrade

- **Traefik does not restart** (same image and static configuration as rc.1–rc.3). From a 1.0.0 or 0.10.0 pre-release: Settings → Updates; from `0.10.0`: re-run the installer of this release. No database migration.

## [1.0.0-rc.3] - 2026-12-05

Third release candidate: M11b hardening, audit follow-ups, CI checks, and operational documentation.

### Security

- **Mutating panel requests reject non-JSON `Content-Type`** (`415 Unsupported Media Type`), closing simple-CORS `text/plain` / form-encoded payloads while keeping bodyless `POST`/`DELETE` requests and GitHub `application/x-www-form-urlencoded` webhooks working.
- **Container capabilities allowlisted on create/update**: `AddCapabilities` accepts only a safe Linux capability allowlist (`NET_BIND_SERVICE`, `CHOWN`, etc.) when creating or updating an app, rejecting `ALL`, `SYS_ADMIN`, and `SYS_PTRACE`. Existing apps with older capabilities continue to reconcile and redeploy, and `dermaga doctor` (`capabilities`) warns.
- **Master key protection**: `dermaga` refuses to start and generate a new `master.key` if the key file is missing while the database already holds encrypted secrets.

### Fixed

- **Disk-full guard fails closed (`DISK-3`)**: if `df` fails or its output cannot be parsed, `Enqueue` now refuses the build with an error explaining why and what to check, instead of allowing the build to proceed.
- **Webhook bursts no longer drop the newest push (`DEP-5`, `SEC-13`)**: rate-limited `push` deliveries (`429`) are coalesced per repo so the newest push supersedes older pending ones and is delivered to `OnPush` once the burst settles.
- **Atomic release-number allocation**: `CreateDeploymentWithNextRelease` computes the next `release_number` and inserts the deployment in one transaction under the engine lock, preventing `UNIQUE` constraint races between concurrent triggers.
- **Audit log `Total`**: `GET /api/audit-logs` now returns the total matching row count (`COUNT(*)`) rather than the current page length.
- **Session timeout testability (`ADM-3`, `SEC-7`)**: `sessionMiddleware` uses the injectable `Config.Now` clock, with unit tests covering idle (12 h), absolute (7 d), and sliding `TouchSession` extension.

### Changed

- **CI (`R10`)**: added `go test -race` for `internal/server`, `internal/deploy`, and `internal/update`, plus a Playwright Chromium job running the full browser suite.
- **Docs**: added [docs/THREAT-MODEL.md](docs/THREAT-MODEL.md) and [docs/OPERATIONS.md](docs/OPERATIONS.md); updated `docs/ARCHITECTURE.md` §6.2 to match actual app runtime states.

### Upgrade

- **Traefik does not restart** (same image and static configuration as rc.1 and rc.2). From a 1.0.0 or 0.10.0 pre-release: Settings → Updates; from `0.10.0`: re-run the installer of this release. No database migration.

## [1.0.0-rc.2] - 2026-12-03

Second release candidate: fixes from an independent audit of rc.1.

### Security

- **The panel only accepts changes from its own page**: a request that changes something must come from exactly the panel's address, port included. Before, a page on another `localhost` port of the same laptop (a development server, for example) could make the browser trigger panel actions such as a deploy or restart while the panel was signed in.
- **Sign-in attempts are handled one at a time per client**, so sending many at once no longer gets around the waiting time after wrong passwords; at most two passwords are checked at the same time, which keeps memory use bounded (each check uses 64 MiB).
- A branch name must be a valid git branch name (no leading `-`, no `..`, spaces or the characters git refuses); dermaga also passes it to git so that it can never be read as an option.
- The recovery socket refuses passwords shorter than 8 characters, as `dermaga admin set-password` already did.

### Fixed

- Buttons no longer fade in when they become usable again (for example "Run checks" on Settings → Health once the checks finish), so they always have full contrast in both themes.
- Error messages and command output no longer contain internal requirement codes.

### Upgrade

- **Traefik does not restart** (same image and static configuration as rc.1). From a 1.0.0 or 0.10.0 pre-release: Settings → Updates; from `0.10.0`: re-run the installer of this release. No database migration.

## [1.0.0-rc.1] - 2026-12-03

First release candidate for 1.0.0: fixes carried over from 0.10.0 and a security update of Traefik.

### Security

- **Traefik v3.7.20** (was v3.7.19): fixes GHSA-3rh5-223h-cpwr, GHSA-42x2-976f-ph52 and GHSA-9657-c2gv-wjpj.

### Fixed

- **A new Traefik image no longer means a long outage**: dermaga used to restart Traefik before the new image was on the server, so nothing answered while it downloaded (about 85 s on the test server). Now the old Traefik keeps serving during the download and is restarted once the image is there; the panel answers at once. If the download fails or dermaga stops meanwhile, the next start finishes it (dermaga compares the image Traefik runs with the one it pins), and `doctor` warns ("traefik image") until then.
- `doctor` lists a failed certificate renewal under **certificates** (a warning naming the domain and the reason), no longer as a "traefik file provider" failure; the warning clears once a later renewal succeeds, and errors of Traefik's certificate resolver itself are shown there too.
- `dermaga doctor` run from a shell uses the same DNS resolver as the daemon, so it no longer reports a false "domains dns" failure where a test resolver is set.

### Changed

- `golang.org/x/mod` v0.43.0; CI and release builds use the current `debian:trixie-slim` image.
- Migration guide, clean-up step: remove the Traefik images no container uses any more (such as vps-setup's).

### Upgrade

- **Traefik restarts once** (new image). The image is downloaded first while Traefik keeps serving (about 11 s on the test server), then Traefik restarts, which costs a short gap: on the test server at 20 req/s per app, 1 of about 4000 new connections failed (it had waited 0.87 s during the restart, then was cut); a client that keeps connections open saw a burst of handshake errors in the same ~0.1 s (in a separate measurement at 50 req/s, 3 to 5 new connections failed; some get Traefik's default certificate before it loads the stored ones). Connections that arrive while it restarts mostly wait instead of failing. From `0.10.0`, re-run the installer of this release (a stable server is not offered release candidates in the panel); from a 0.10.0 pre-release, Settings → Updates. No database migration.

## [0.10.0] - 2026-12-03

Updating dermaga from the panel, and moving a `vps-setup.sh` server to dermaga. Pre-releases rc.1 to rc.6 were tested on `dermaga-vm`; this section sums them up.

### Added

- **Settings → Updates (`UPD-1`)**: "Check for updates" asks the release page only when clicked (`NFR-8`) and shows the newer version, its release notes and its upgrade notes (whether Traefik restarts). A server running a pre-release is offered pre-releases too; a stable server only releases.
- **Update from the panel (`UPD-2`, `SEC-22`)**: the binary is kept only if its SHA-256 matches the release's `checksums.txt`; a job outside `dermaga.service` keeps the running binary as `dermaga.previous`, replaces dermaga and restarts it, while apps and Traefik keep serving (`REL-11`). Refused while a deployment, rollback or route change runs, and at 95 % disk or more.
- **Automatic restore (`UPD-3`)**: a new version that does not answer within 60 s, or is restarted by systemd within 15 s, is replaced by the previous one, with the database as it was; "Last update" and the audit log say what happened.
- **Database backup before every migration** (`VACUUM INTO`, checked with `integrity_check`, newest 3 kept), and **`dermaga update rollback`** from a shell, which restores that backup when the older binary needs it.
- **Installer re-run updates the same way (`UPD-4`)** on a server running 0.10.0 or later.
- `GET /api/health` (public, only the version); release notes on GitHub are the version's `CHANGELOG.md` section.
- **Moving from `vps-setup.sh` (`MIG-1`–`MIG-3`)**: `docs/MIGRATING-FROM-VPS-SETUP.md`, rehearsed on `dermaga-vm` with two real apps: the only interruption per app is one Traefik restart at the cutover, about 0.14 s. `dermaga migrate bridge` keeps the old containers serving through dermaga's Traefik until each app moves.
- `doctor` warns when Traefik's files were written by another tool; the daemon names foreign files at start and downloads its Traefik image ahead while another Traefik runs.

### Fixed

- The installer no longer stops over `vps-setup.sh`'s firewall table, and a foreign `web.network` is left alone.
- Removing an app removes its route before stopping its container, so another route for the same domain takes over without failed requests.
- `dermaga migrate bridge` no longer writes an empty section that Traefik refuses for the whole file provider.

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0`; no database migration. From `0.9.0`, replace the binary (`docs/SETUP.md` §6.3), since 0.9.0 has no Update button; from any 0.10.0 pre-release, update in the panel (Settings → Updates). Measured on `dermaga-vm` for every step from 0.9.0 to rc.5 with 0 failed requests (`docs/SETUP.md` §6.3).

## [0.10.0-rc.6] - 2026-12-03

### Fixed

- `dermaga migrate bridge` wrote `"middlewares": {}` for containers without middleware labels; Traefik refuses that ("middlewares cannot be a standalone element") for the whole file provider, so no route change of any app would load while the bridge file existed (found on `dermaga-vm` with a plain labelled container; `vps-setup.sh`'s labels always carry a headers middleware). Empty sections are left out.

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0`; no database migration. From rc.1 or later, update in the panel (Settings → Updates).

## [0.10.0-rc.5] - 2026-12-03

### Fixed

- Removing an app stopped its container while Traefik still routed its domain to it: when another route serves the same domain (the `dermaga migrate bridge` routes while moving from `vps-setup.sh`, or a new app), visitors got 502 and 504 answers for about 3 seconds (6 of 1200 requests in the rehearsal). The route now goes first, and the container is stopped after the same 10-second drain as after a deploy.

### Added

- `docs/MIGRATING-FROM-VPS-SETUP.md`: moving a server set up with `vps-setup.sh` to dermaga, rehearsed on `dermaga-vm` with two real apps, with the measured interruptions and the ways back.

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0`; no database migration. From rc.1 or later, update in the panel (Settings → Updates).

## [0.10.0-rc.4] - 2026-12-03

Found while moving a `vps-setup.sh` server to dermaga on `dermaga-vm` (M10b spike).

### Added

- **`dermaga migrate bridge`**: for moving a server set up with `vps-setup.sh` (`docs/MIGRATING-FROM-VPS-SETUP.md`). It turns the Traefik labels of the running app containers into one route file in dermaga's Traefik folder, so after the switch to dermaga's Traefik the old apps keep serving with their own headers and redirects. A dermaga app for the same domain takes over as soon as its route is live. Run it again after removing an old app; the file goes when none is left.
- `doctor` warns when Traefik's unit, sockets or static config were written by another tool (for example `vps-setup.sh`): dermaga leaves them alone, so apps deployed in dermaga are not served by that Traefik. It is a warning, so installing next to `vps-setup.sh` still passes the installer's health check.
- While another tool's Traefik runs, the daemon downloads dermaga's pinned Traefik image in the background, so the switch later does not wait for it (94 s on `dermaga-vm`).

### Fixed

- The installer stopped over `vps-setup.sh` ("live firewall ruleset does not match expected SSH port(s)"): the old `/etc/nftables.conf`'s table stayed loaded next to dermaga's. Tables the replaced file declared are now removed once dermaga's table is live, so the firewall never has a gap; any other table that opens an unexpected SSH port still stops the installer.
- The daemon rewrote a `web.network` without dermaga's marker (`vps-setup.sh`'s) although it reported it as foreign; foreign files are now left alone, as DEC-17 says.
- The daemon's startup log did not name the foreign files it leaves alone; it now lists them.

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0`; no database migration. From rc.1 or later, update in the panel (Settings → Updates).

## [0.10.0-rc.3] - 2026-12-02

### Fixed

- The release run of `v0.10.0-rc.2` failed in `TestUpdatesAPI_UPD1_UPD2` ("update_started missing from the audit log"): the update showed "restarting" before it wrote `update_started` to the audit log, and the test read the log in between. The entry is now written first (reproduced in 145 of 300 runs with `-race -cpu 1,2`, 0 of 300 after the fix).
- `dermaga update rollback` accepted a 404 from `/api/health` from any version (rc.2): a 404 now counts as answering only when the version the binary reports (`dermaga version`) is older than `v0.10.0-rc.1`, the first with `/api/health`; for that version and later, or when the version cannot be read, a 404 is a failure and the rollback goes forward again (owner rule).

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0`; no database migration. From rc.1, update in the panel (Settings → Updates); the rc.3 VM run measures it.

## [0.10.0-rc.2] - 2026-12-02

Tagged but not released: the release workflow failed on a test race (fixed in rc.3).

### Fixed

- `dermaga update rollback` to a version without `/api/health` (0.9.0) waited for that endpoint, judged the version "did not start" after 60 s and went forward again; an answer of 404 from the panel now counts as an older dermaga answering, and the rollback names its version from the binary (found on `dermaga-vm` with v0.10.0-rc.1; apps kept serving).
- A refused download showed both SHA-256 values on one unbroken line that ran out of the Updates card; long server messages now wrap (found on `dermaga-vm` with v0.10.0-rc.1).

### Changed (test environment)

- `test/vm/release_source.sh`: a test release source on `dermaga-vm` (`up`, `publish TAG BINARY [tamper]`, `hits`, `down`) for update checks without a real release.
- The Updates browser tests run on Chromium: Firefox's content process segfaults on that tab, also with Playwright 1.65.2 and in the official Playwright image (open item for M11); the other browser tests stay on Firefox.

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0`; no database migration. `0.9.0 → 0.10.0-rc.1` measured on `dermaga-vm` under `oha` at 50 req/s: 6001 × 200, 0 errors (`docs/SETUP.md` §6.3). From rc.1, update in the panel (Settings → Updates); the rc.2 VM run measures it.

## [0.10.0-rc.1] - 2026-12-02

### Added

- **Settings → Updates (`UPD-1`)**: "Check for updates" asks the release page only when clicked (`NFR-8`) and shows the newer version, its release notes, what will happen and the release's own upgrade notes (whether Traefik restarts). A server running a pre-release is offered pre-releases too; a stable server only releases.
- **Update from the panel (`UPD-2`, `SEC-22`)**: downloads the binary for the server's architecture and keeps it only if its SHA-256 matches the release's `checksums.txt`; then a job outside `dermaga.service` keeps the running binary as `dermaga.previous`, replaces dermaga and restarts it. Refused while a deployment is queued or building, while any app's release, rollback or route change runs, and at 95 % disk or more. Apps keep serving (`REL-11`).
- **Automatic restore (`UPD-3`)**: if the new version does not answer within 60 s, or systemd restarts it within 15 s, the previous version comes back with the database as it was before the update; the panel shows what happened under "Last update", and the audit log records it.
- **Database backup before every migration**: `dermaga.db.before-<version>` is written with `VACUUM INTO` (it includes what is still in the WAL), checked with `integrity_check`, and required before a migration runs; the newest 3 are kept.
- **`dermaga update rollback`**: goes back to the previous version from a shell, restoring the database backup when the older binary would refuse the newer schema; a second run goes forward again.
- **Installer re-run updates the same way (`UPD-4`)**: on a server running 0.10.0 or later, `install.sh` of a newer release hands the verified binary to the installed dermaga's update job (automatic restore included). From 0.9.0 it replaces and restarts as before.
- `GET /api/health` (public, only the version) for the update job and the installer.
- Release notes on GitHub are the version's `CHANGELOG.md` section (the panel shows them); a tag without a section is not released.
- Test only: `DERMAGA_RELEASES_URL` (https, or http to this machine) points the check at a test release source on `dermaga-vm`; `doctor` warns while it is set.

### Upgrade

- **No Traefik restart**: no change to Traefik's static configuration, unit or image since `0.9.0` (`git diff v0.9.0` on `internal/quadlet`, `internal/traefik`, `internal/reconciler` is empty). No database migration. Upgrade from `0.9.0` by replacing the binary (`docs/SETUP.md` §6.3); measured impact under `oha` follows from the rc.1 VM run.

## [0.9.0] - 2026-12-02

### Added

- **App runtime status & crash loop (`RUN-1`, `RUN-2`, `DASH-2`)**: Dashboard app cards and App Overview show the live release's systemd unit state (`running`, `starting`, `restarting`, `Crash loop`, `stopped`), uptime, cumulative unit restarts, and live CPU/memory from `podman stats --no-stream` (cached 5 s). Crash-loop detection uses a 5-minute restart window ($\ge 3$ restarts), `Result=start-limit-hit`, or repeating `SubState=auto-restart` (ignoring old cumulative restarts) and shows the last 15 `journalctl` lines with a link to full logs.
- **Restart action (`RUN-3`)**: `POST /api/apps/{id}/restart` and the **Restart** button on App Detail with a confirmation dialog stating the brief interruption and recommending Deploy/Redeploy for zero downtime; recorded in Activity (`AUD-1`).
- **Ignored-push Activity throttling (`APP-8`)**: repeated `push_ignored` entries for the same `(app, ref, reason)` are throttled to once per 15 minutes in Activity while `Settings → GitHub` ("Last ignored push") always updates with the latest timestamp and 15-minute count.
- **System page (`/system`, `DASH-1`, `DISK-3`)**: new sidebar link and page showing `dermaga`/schema/Podman/Traefik versions, host uptime, CPU cores and load average, available RAM and swap, pending security updates, reboot-required flag, and the 5-category disk breakdown with a safe **Clean up** button (never deleting live or rollback releases).
- **Dashboard warnings (`DASH-3`)**: consolidated warnings banner on `/` surfacing fast local `doctor` failures, cached network `doctor` failures, low disk (>=85% warn, >=95% fail), expiring certificates (`TLS-4`), and crashing apps (`RUN-2`) with links to inspect.
- **Disk protection (`DISK-1`, `DISK-2`, `DISK-3`)**: daily background cleanup and post-deploy cleanup (dangling images, build cache, build logs beyond the last 20 deployments per app, orphan git mirrors of removed apps, idle build workspaces), plus automatic refusal of new builds at >=95% disk usage while running apps keep serving.
- **Settings → Health (`DOC-1`, `DOC-2`)**: added Traefik file-provider error checking, DNS checks for all configured domains + hook domain, and live GitHub App key/reachability validation; `RunLocal` powers Dashboard `DASH-3` without network calls, while `Run` powers `Settings → Health` and `dermaga doctor`.

### Fixed

- Increased `ui/e2e/panel.test.ts` multi-page axe-core journey timeout to `90_000` ms so it no longer hits the default 30 s limit under 6-worker parallel load (took 26.1 s on 6 workers, 14.5 s solo).
- `podman system df --format json` on Podman 5.4.2 returns a JSON array with `RawSize`/`RawReclaimable` instead of an object; `DiskBreakdown` now parses both formats so Podman image/container usage is reported accurately on `/system` (found on `dermaga-vm` with `v0.9.0-rc.2`).
- `POST /api/apps/{id}/deploy` now returns HTTP `507 Insufficient Storage` with the >95% disk message when `Enqueue` refuses a build due to `ErrDiskFull` (found on `dermaga-vm` with `v0.9.0-rc.2`).

### Upgrade

- **No Traefik restart**: `0.9.0` does not change Traefik's static configuration, unit, or image (`0.8.0 → 0.9.0-rc.1 → 0.9.0-rc.2 → 0.9.0-rc.3` measured on `dermaga-vm` under `oha` at 50 req/s: 6001 × 200, 0 errors at every step; see `docs/SETUP.md` §6.3).

## [0.8.0] - 2026-12-01

### Added

- **Domains tab (`APP-2`)**: primary domain, aliases and redirects to the primary (301, with a one-click `www` ↔ apex redirect), an app-wide path prefix, make primary and remove; every change is the whole set, validated by the server (no wildcards, `xn--` form for non-ASCII names, not the hook domain, not another app's domain).
- **Safe route changes (`APP-10`)**: a domain change goes live only after Traefik answers through a verify router on the live release; otherwise the previous route file is written back, nothing is saved and Traefik's own error is shown. While another change of the app runs, a change waits up to 4 s for the domain watcher's own route proof and is otherwise refused with a message naming the change in progress (a new release, a rollback, another route change).
- **DNS gate (`TLS-2`)**: a domain is routed, and so gets its certificate requested, only once its DNS points to this server; waiting domains are checked every 5 minutes and on "Check again", with the record to create shown in the panel (DEC-38).
- **Certificate status (`TLS-3`, `TLS-5`)**: active with expiry, waiting for DNS, requesting, or failed with the certificate authority's reason in plain words, its own detail and the next automatic try; the hook domain shows its certificate in Settings → Hook Domain (DEC-41).
- A domain without a certificate whose order failed leaves the route until "Check again" or the hourly retry, because Traefik retries every failed order on any config change (DEC-38).
- **Expiry warnings (`TLS-4`)**: certificates with less than 1/6 of their lifetime left (Traefik renews at 1/3) show on the dashboard and in `dermaga doctor`.
- Migration `0006`: DNS and certificate state per domain; domains that exist before the upgrade stay routed.
- **Headers & Middleware tab (`APP-3`, `APP-4`)**: an app uses the server's response headers or its own list (prefilled from the defaults; a header with an empty value is removed from responses; "Turn all off", "Reset to server defaults", a preview of what every response carries), and sets compression, rate limit (server default, custom or off), basic-auth users (passwords of at least 12 characters with a Generate button, stored only as bcrypt hashes), an IP allowlist and a max request body of at most 32 MB. Each section's Save is applied through Traefik before it is stored, like a domain change (`APP-10`).
- **Settings → Defaults (`APP-11`)**: the response headers and rate limit of every app without its own, and the memory, CPU and process limits new apps start with; shows how many apps use them. Saving rewrites `00-global.yml` once, proven through Traefik with its own verify router, and apps that use the defaults follow at once without a new route file (DEC-42, DEC-45).
- Migration `0007`: an app's headers and middleware (`apps.routing`).
- `DERMAGA_DNS_RESOLVER` (test only, set by a drop-in on `dermaga-vm`): DNS checks ask that server; the daemon logs it at start and `doctor` warns while it is set (DEC-44).

### Changed

- Every host of an app now has its own Traefik router and certificate (DEC-39); one domain with wrong DNS or a failed order no longer blocks the certificate of the others. The first sync after an upgrade rewrites existing route files this way, proven through Traefik.
- The switch, the startup reconciler and panel edits build the route with one function (`deploy.RouteSpecFor`, DEC-40).
- The new-app wizard checks the domain's syntax on the server.
- **Existing apps get compression and the server rate limit (100 requests/s per visitor IP, burst 200) on upgrade**, as with `vps-setup.sh`'s `secure` chain (owner decision; the M8 spike showed Traefik sees the real client IP through socket activation). The default headers are now rendered as response headers in `00-global.yml` (same responses as before, so each one can be removed) and referenced by app routes.
- Basic-auth passwords are hashed at bcrypt cost 5 (3.8 ms of Traefik CPU per request on a 2-vCPU server, against 19 ms at cost 10).

### Fixed

- A path prefix shared by several domains appeared once per domain in the strip-prefix middleware.
- A domain change Traefik did not load left the panel without any answer: the proof waited the 30 s switch timeout while the panel's HTTP write timeout is 15 s, so the reply was cut ("Empty reply from server"; the route and the domains were correctly kept). Route changes now wait at most 8 s and the panel shows Traefik's error (found on `dermaga-vm` with v0.8.0-rc.1).
- Certificates with less than a day left read "expires in 0 days"; they now say "expires in less than a day" or "expired on", with the time.
- The dashboard's `certificate_warnings` was `null` instead of an empty list when nothing is close to expiry.
- When the server itself could not reach the certificate authority (no outgoing connection or DNS), the reason said the authority could not reach the server on port 80; it now says the server could not reach the authority and what to check.
- "Check again" or a Save of domains, headers or middleware pressed while the domain watcher was proving a route got 409 "A release of this app is starting or switching traffic" although no release ran. The app lock now records who holds it: a panel change waits up to 4 seconds for the watcher's proof (which takes 2–3 s, because Traefik applies file changes at most every 2 s), and any other refusal names the change in progress (a new release, a rollback, another route change) (found on `dermaga-vm` with v0.8.0-rc.4; the 2 s wait of rc.5 proved too short on the VM, DEC-46).
- A route the startup reconciler wrote right after an upgrade (crash recovery mid-switch, or a missing route file) could reference a server default (`default-headers@file`) that the `00-global.yml` still on disk did not define yet, and Traefik disables such a router. The reconciler now writes the built-in value into the route instead; the watcher puts the reference back, with proof, once `00-global.yml` is current (found in the rc.3 review).
- When Traefik already had its ACME client and the certificate authority became unreachable, the reason still said the authority could not reach the server on port 80; any failure to talk to the authority now gets the server-to-authority reason (found on `dermaga-vm` with v0.8.0-rc.3).
- A route, headers, middleware or defaults change that Traefik refused could show a per-request error logged meanwhile (a 413 from the body limit) as Traefik's reason; only configuration errors count now.
- A certificate order refused with `accountDoesNotExist` showed the generic reason; it now says that the certificate authority no longer knows the server's ACME account and how to make Traefik register again.

### Upgrade

- **No Traefik restart**: 0.8.0 does not change Traefik's static configuration, unit or image; the upgrade rewrites `00-global.yml` and the app route files with proof and leaves Traefik running. Measured on `dermaga-vm` at every step from 0.7.0-rc.5 through 0.8.0-rc.6: 6001 requests at 50 req/s, 0 errors each (upgrade notes in SETUP §6.3).
- Existing apps get compression and the server rate limit on upgrade (see Changed), and the domains they had stay routed.

### Changed (test environment)

- `test/vm/setup_pebble.sh` runs Pebble with real validation plus two `pebble-challtestsrv` instances and the `DERMAGA_DNS_RESOLVER` drop-in, resets Traefik's ACME account when Pebble is recreated, restarts nothing when nothing changed, and has `down`; `test/vm/test_dns.sh` sets a test domain's DNS case (good, wrong, failing). `test/vm/seed.sh` brings the M8 demo state (domains in each certificate state) and `m7_invariants.py` checks that route files match the domains (negative controls added).
- `setup_pebble.sh down` left `~/.config/dermaga-test` behind: the DNS records were replayed after `down` too, which recreated the folder; replay now runs only after `up`.
- The demo-state invariants also check that every `default-*@file` an app route references is defined in `00-global.yml`; `seed.sh` lists the M8b demo state (testapp's own headers with `X-Demo-Header`, basic-auth user `demo`).

## [0.7.0] - 2026-11-27

### Added

- **Zero-downtime redeploy (`DEP-1`, `DEP-2`)**: a new release starts next to the live one, is health-checked, and the route moves through three atomic writes, each proven through Traefik with a token the verify router echoes (DEC-33); the old release drains 10 s and stops. Any failure before the switch completes restores the live-only route and removes the candidate.
- **Rollback (`DEP-4`)** to the last 5 releases that were live: no rebuild, the release's own image and immutable encrypted env version (DEC-32); refused while the app builds ("Cancel the running build first").
- **Memory check** before the build and before the start, and up front in the deploy and rollback dialogs.
- **Restart recovery (`DEP-10`)**: after a crash mid-switch the route file decides which release is live; leftover verify routers are removed in place.
- Migration `0005`: env versions, `rolled_back`, per-release runtime config, watch paths; pre-0005 release snapshots are converted at start.
- Panel: Deployments tab with Redeploy (latest or a specific commit) and Roll back, rollback confirmation listing env variable names that differ, live status of the started release.
- App containers run with `RunInit=true` (DEC-34).
- **Push-to-deploy (`APP-8`, `DEP-5`, `UI-7`)**: a verified GitHub push to an app's branch queues a release of that commit; pushes to other branches and tags, deleted branches, pushes with deploy on push off, pushes whose changed files match no watch path, and repeats of a commit that is already queued, building or live are ignored with the plain reason in Activity (DEC-37). A push that lists no files deploys anyway.
- **Watch paths**: one pattern per line in Settings → Deploy on push (a trailing `/` means the whole folder, `*` stays within one folder), validated by the server.
- **Live deployment status**: the app page refreshes every 3 s while the tab is visible, so push-started deployments appear without a reload.
- Settings → GitHub shows the last ignored push and why; the rollback dialog says that the next push will deploy over the rollback while deploy on push is on.
- `test/vm/smoke_ui.mjs`: UI smoke test of a freshly installed VM through an SSH tunnel (first-run setup, Dashboard at 1280/1920/375 in both themes, values compared with the API, no requirement codes).
- `test/vm/m7_invariants.py` (the `seed.sh` M7 check) with a local negative control, `test/vm/m7_invariants_control.sh`.
- `test/vm/seed.sh` for M7: starts Pebble when missing and checks one live release per app, no leftover verify router and containers only for live releases.
- `oha` 1.17.0 and `gosmee` 0.32.1 pinned with checksums for the M7 VM journey (`docs/DEPENDENCIES.md`).

### Changed

- `ui/e2e/panel.test.ts` checks URLs by path, so the browser suite also runs on another port.
- The Dashboard's Version card truncates long development versions on one line; the full value is in the tooltip.
- `test/vm/m3_check.sh access` schedules the fail2ban unban on the VM before the denied logins (`systemd-run` timers at +60 s and +120 s), waits for a new login, and proves the ban from `/var/log/fail2ban.log`. The earlier ControlMaster unban could not work: the nftables ban also rejects packets on the already-open connection.

### Fixed

- Removing an app left its empty folder under `~/.cache/dermaga/builds`, and a daemon killed during a deploy left that deploy's Quadlet dry-run folder there; app removal now deletes the folder and the daemon clears the build scratch folder on start (found on `dermaga-vm` with v0.7.0-rc.4).
- After a crash the startup reconciler left the stopped release's env file (runtime secrets) on disk; orphan units now go with the same cleanup as after a normal switch (`deploy.RemoveReleaseUnit`), stray env files are removed, and the image of a release interrupted by the restart is removed.
- A release adopted after a crash had no log: the log is now saved at every stage line and every 2 s while the release builds, starts and switches.
- A release that lost its traffic just before a restart was stopped at once; it now drains for the same 10 s as after a normal switch.
- Secret values shorter than 4 characters were masked inside unrelated log text (a commit SHA showed `[MASKED]`); they are no longer masked, and the env editor says so under such a value (DEC-36).
- The startup reconciler re-rendered missing app units with an image that never existed and without limits or env file; it now renders exactly what the deploy engine deployed.
- Switch verification failed for every domain whose certificate was still pending (rc.1): Traefik's `sniStrict` refuses the TLS handshake on 443. The verify router now listens on an internal plain-HTTP entrypoint (`:8099` inside the Traefik container, never published) that dermaga reaches through the rootless netns (DEC-33). A binary upgrade applies the new `traefik.yml` itself and restarts Traefik once.
- `test/vm/smoke_ui.mjs` expects the version the VM's binary reports instead of a fixed one.
- `test/vm/setup_pebble.sh` removes dermaga's marker from `traefik.yml`, so a daemon restart can no longer re-render it back to Let's Encrypt during tests.
- `docs/SETUP.md` §4.2 pointed gosmee at the panel, which never serves `/hooks/github-app`; §7 explains why `on_reboot=restart` needs a cold start after reverting a running snapshot.

## [0.6.2] - 2026-11-26

### Changed

- **Full-width panel**: the main content area no longer has a maximum width; it fills the space next to the sidebar with `px-4 md:px-6 lg:px-8` padding, and the app grid gains columns on wide screens (`xl:grid-cols-3 2xl:grid-cols-4`). Login, setup, the GitHub callbacks, the new-app wizard and single forms keep a readable width.
- **Server overview** replaces the Dashboard's "Host Health" strip, showing only values the API returns: status with uptime and "Database: healthy" (schema version in a tooltip), dermaga's own memory (amber above the 30 MB idle budget), the number of apps, and the version. The earlier strip labelled the Go runtime's `Sys`/`Alloc` figures in a way that could be read as host memory; host CPU, RAM and disk move to the M9 System page.
- **No requirement codes in visible panel text** ("Footprint (NFR-2)", "Target < 30 MB", "(AUD-1, AUD-2)", "(APP-5)"–"(APP-9)", "(SRV-1)"); codes stay in comments, CLI output and raw HTTP error bodies.
- The tagline footer is removed; the version stays in the sidebar.
- **Narrow header**: the theme toggle and `Log out` move to the top row so the page links fit at 375 px without clipping.

### Fixed

- Playwright axe checks wait for running CSS transitions before measuring contrast (`ui/e2e/helpers.ts`), which removes intermittent mid-transition contrast failures after a theme toggle.

## [0.6.1] - 2026-11-26

### Changed

- **UI redesign (Coolify-inspired)**: replaced the desktop top bar with a persistent left sidebar (bottom-pinned theme toggle and `Log out`), switched the Dashboard to an apps-first layout above a compact 4-stat Host Health strip, added a dedicated `/apps` page, renamed **Audit Log** to **Activity** (`/activity`, with `/audit-logs` redirecting to `/activity`), and adopted vertical sub-navigation (`SubNav`) for App Detail and Settings with `PageHeader` and `StatusBadge`.
- **Frontend hygiene**: added `ui/.prettierrc.json` (`prettier-plugin-svelte` + `prettier-plugin-tailwindcss`), enforced Tailwind v4 canonical classes and `cssConflict` checks via `@tailwindcss/node`'s `canonicalizeCandidates` + `candidatesToCss` in `make check`, and enabled `svelte-check --fail-on-warnings`.
- **License**: switched the repository license from Apache-2.0 to MIT (`LICENSE`, `ui/package.json`), attached `LICENSE` to GitHub Releases and `checksums.txt`, and rewrote `README.md` for `v0.6.0`+ with new UI screenshots.

## [0.6.0] - 2026-11-26

### Added

- **M6a build pipeline & first deploy backend (`WIZ-2`–`WIZ-3`, `APP-1`, `APP-5`–`APP-7`, `APP-9`, `DEP-3`, `DEP-5`–`DEP-9`, `LOG-1`–`LOG-2`, `UI-5`, `UI-6`)**:
  - `internal/github`: branch listing (`WIZ-2`), commit resolution, and repo tree/Containerfile/Dockerfile/`EXPOSE`/`.gitmodules`/`filter=lfs` inspection (`WIZ-3`) using repo-scoped installation tokens (`GHA-5`).
  - `internal/store`: migration `0004_m6_apps_deploy.sql` (health consecutive threshold, resource/capability limits, deployment `error_message` and `image_ref`), `FailInFlightDeployments` crash/restart recovery, `DeploymentStatusLabel` (`DEP-9`), and `0003 -> 0004` upgrade test.
  - `internal/builder`: bare Git mirrors in `~/.cache/dermaga/mirrors` with `GIT_CONFIG_*` auth (no token in URLs, `.git/config`, or `ps`), `git archive` export, `podman build` with `--memory`/`--cpus`/timeout limits (`DEP-7`), chunk-boundary-safe `SEC-9` secret masking, and bounded `LogHub` (`DEP-8`, `LOG-2`).
  - `internal/deploy`: single global build queue (`DEP-5` superseding queued triggers), first-deploy Quadlet + `podman-system-generator --dryrun` + netns/command/stability-window health checks (`APP-5`) + Traefik dynamic route, process-group cancel (`DEP-6`), failure/cancel cleanup leaving no unit/container/image/route (`DEP-3`), and app removal (`APP-9`).
  - `internal/server`: REST API routes for repo inspection, DNS check, app CRUD, encrypted runtime/build-time env (`APP-1`) with audited reveal (`UI-5`, `AUD-1`), deploy/cancel, typed-confirmation delete (`UI-6`), and SSE streams for build logs (`LOG-2`) and runtime logs (`LOG-1`).

## [0.5.0] - 2026-11-25

### Added

- **GitHub App connection (`GHA-1`–`GHA-6`, `SEC-9`, `DEC-09`, `DEC-29`)**:
  - `internal/github`: GitHub App manifest builder (`Contents: read`, `Metadata: read`, `push` event, private App), RS256 App JWT signing (`crypto/rsa`), `POST /app-manifests/{code}/conversions`, `PATCH /app/hook/config` with freshly generated 32-byte webhook secret (`content_type: "json"`), installation/repository listing, and per-fetch repo-scoped installation tokens kept in memory only, all pinned to `X-GitHub-Api-Version: 2026-03-10`.
  - Migration `0003_github.sql` (`github_installations`, `github_repositories`, `webhook_deliveries`) with `0002 -> 0003` upgrade coverage, AES-256-GCM encryption at rest for App PEM, client secret, and webhook secret, and `doctor` GitHub status check.
  - **Settings → GitHub** UI (`ui/src/lib/components/GitHubSettings.svelte`, `/settings/github/callback`, `/settings/github/install-callback`): hook-domain prerequisite blocker, guided 3-step connect card, single-use session-bound `state` CSRF protection + `SEC-3` Host/Origin checks, installations/repositories view (stacked rows on narrow screens), and typed-confirmation Disconnect with GitHub deletion instructions.
- **GitHub webhook intake & `hook-relay` (`GHA-7`, `GHA-8`, `SEC-11`–`SEC-14`, `DEC-30`)**:
  - `internal/quadlet/hook_relay.go` & `internal/reconciler`: rootless `hook-relay.container` (`Rootfs=` empty directory, no base image, `ReadOnly=true`, `NoNewPrivileges=true`, `DropCapability=ALL`, `Network=web.network`, 25 MiB+64 KiB byte cap, `DefaultDependencies=false` per `DEC-06`, `After=dermaga.service`), wired into `01-hook-domain.yml` on connect and cleanly removed on disconnect.
  - `internal/webhook`: `POST /hooks/github-app` on `$XDG_RUNTIME_DIR/dermaga/hooks.sock` (`0600`), 25 MiB `http.MaxBytesReader` (`413`), constant-time HMAC-SHA256 verification before JSON parsing (`401` + oracle-safe logging per `SEC-11`), `X-GitHub-Delivery` deduplication (`202`, `SEC-13`), per-repo rate limiting (`429`), event filtering (`push`, `installation`, `installation_repositories` per `SEC-12`), `GHA-7` installation/repo sync, and uniform `202` for unknown repos (`SEC-14`).

## [0.4.0] - 2026-11-25

### Added

- **First-run setup mode (`SETUP-1`, `SEC-8`)**: server-enforced redirect to `/setup` while no admin password exists, API refusal in setup mode, single-use 32-byte setup tokens stored as SHA-256 hashes with 24 h expiry, constant-time verification, rate limiting, and exchange for a short-lived `HttpOnly; SameSite=Strict` setup session cookie (with URL token stripped via `history.replaceState`).
- **Setup wizard & TOTP enrolment (`SETUP-2`, `ADM-1`)**: `/setup` UI with token paste fallback + PRD guidance, admin password step with strength meter and server-side policy enforcement, optional TOTP enrolment (`crypto/hmac` RFC 6238 + `github.com/skip2/go-qrcode` inline SVG, ±1 step skew, replay protection, copyable Base32 secret and `otpauth://` URI), persistent TOTP-disabled warning banner in the panel and `dermaga doctor` (`DOC-2`), and TOTP verification on `/login`.
- **Setup link in CLI & installer (`SETUP-3`, `INST-12`)**: `dermaga panel` requests a fresh setup token over `daemon.sock` when uninitialized and prints `http://localhost:7070/setup?token=...`; `install/install.sh` prints the first-run link with `dermaga admin set-password` as fallback.
- **Panel access & security settings (`LAP-3`, `ADM-4`, `ADM-5`, `SEC-10`)**: added `/settings` with **Access** (laptop command, Windows/mobile hints, active sessions list with `user_agent`/`last_seen_at` via migration `0002_sessions_metadata.sql` and "Log out everywhere else"), **Security** (re-authenticated password change ending other sessions; TOTP enable/disable requiring password + current code), and **Hook Domain** (`SETUP-2` DNS A/AAAA check, shared with `/setup` Step 3).
- **Hook domain Traefik router (`APP-2`, `TLS-5`)**: added `01-hook-domain.yml` dynamic config routing only `POST /hooks/github-app` with `tls.certResolver: le` and reconciler integration.
- **Narrow-screen Audit Log (`CONVENTIONS.md` §5.2)**: stacked card rows on viewports `< md` with no horizontal overflow.

### Changed

- **Toolchain upgrade (DEC-25)**: upgraded Go to `1.27.4` (`go.mod`, CI/Release workflows), Bun to `1.4.4` (CI/Release workflows), and `prettier-plugin-svelte` to `4.2.0` (`ui/package.json`, `ui/bun.lock`).

## [0.3.0] - 2026-11-25

### Added

- **Interactive installer** (`install/install.sh`): turns a fresh Debian 13 (x86_64/arm64) server into a hardened dermaga host (`INST-2`–`INST-12`, `SEC-22`). Collects authorized SSH keys (or guides pasting a key), detects private vs public IP without external calls, shows a plan before modifying the host, verifies release binary SHA-256 checksums, sets up `server` with cgroup v2 delegation and lingering, installs `dermaga.service` and Traefik via startup reconciliation, and runs `dermaga doctor`.
- **Host hardening** (`HOST-1`–`HOST-7`): single `server` login user, hardened `sshd` (`AllowUsers server`, key-only, `LogLevel VERBOSE`, local TCP forwarding only), `nftables` default-deny (`inet dermaga` table reloaded without flushing `fail2ban`), `fail2ban` (`sshd` aggressive + `recidive`), `sysctl`, `zram`, `unattended-upgrades`, `systemd-timesyncd`, and `network-online.target` wiring (`DEC-06`, `DEC-22`).
- **Two-phase SSH lockout guard** (`LOCK-1`–`LOCK-5`, `DEC-19`): opens the new SSH port alongside the old port with `Match LocalPort`, detects successful key login from `journalctl`, and closes the old port/password/root access only after proof; restores on failure/timeout/interrupt.
- **Laptop SSH command & host checks** (`internal/access`, `internal/doctor`, `LAP-1`–`LAP-2`): cross-shell `sh -c '...'` command (bash, zsh, fish) that adds a marked `Host dermaga` (or `dermaga-<hostname>`) block with `LocalForward 7070` and matching `IdentityFile`, plus `dermaga doctor` and `dermaga install-settings`.
- **VM verification harness** (`test/vm/drive_install.py`, `test/vm/m3_check.sh`, `test/vm/port_scan.sh`, updated `test/vm/seed.sh`): automated M3b scenarios a–h from `fresh` snapshot.

### Fixed

- **Installer `sshd -T` context**: passed `-C` connection specification to `sshd -T` in `effective_ssh_ports` so Debian 13's `sshd -T` accepts `Match LocalPort` during the open phase.
- **Live-state lockout & firewall verification**: verified live listening `sshd` sockets (`ss -Hltnp`) and the full `nft list ruleset` before skipping or accepting reloads so interrupted reruns never leave old SSH ports open.
- **M3b harness & docs**: closed pty master fd with `SIGHUP -> SIGTERM -> SIGKILL` escalation in `drive_install.py --at-wait hangup`, ordered `m3_check.sh access` to run `server` checks before `denied` checks (preventing premature `fail2ban` bans), and documented passworded `sudo` / `virsh` reboot in `docs/SETUP.md` §3.2.

## [0.2.1] - 2026-11-17

### Fixed

- **Explicit ownership markers for DEP-10**: Added machine-readable ownership markers (`# managed by dermaga; app=<name>`, `# managed by dermaga; network=<name>`, `# managed by dermaga; global`) to all generated Quadlet units and Traefik dynamic configurations. Reconciler strictly ignores and reports files matching naming patterns without the marker as foreign, preventing accidental deletion of user-created units in `~/.config/containers/systemd/`.
- **Safe default against empty database**: Reconciler refuses to delete existing managed units and configs if active app count is 0, protecting against unmounted or incorrectly specified databases; added `--prune` CLI flag to override when empty-database pruning is explicitly intended (`DEC-17`).
- **Traefik negative controls**: Added separate negative test cases for missing middleware and missing service in `test/vm/test_traefik_configs.sh`, explicitly asserting disabled router status and error messages via Python JSON parsing.
- **Allowed-source IP allowlist simulation**: Added allowed source IP simulation in `test/vm/test_traefik_configs.sh` verifying that clients originating from within `192.168.1.0/24` receive HTTP 200 while outside clients receive HTTP 403.
- **Reconciliation negative controls**: Replaced masked `|| true` exit codes with explicit exit code assertions in `test/vm/test_reconciliation.sh`, verified that assertions fail on un-reconciled states, and verified non-zero exit on inaccessible database.
- **Architectural decision references**: Documented `DEC-17` in `docs/ARCHITECTURE.md` and verified all decision citations across documentation.

## [0.2.0] - 2026-11-17

### Added

- **Quadlet generators** (`internal/quadlet`): typed generator producing systemd `.container` and `.network` units with deterministic key ordering, memory and CPU limits, stop timeout, health checks, environment files, and container networking (`APP-5`, `APP-7`, `DEP-5`, `DEP-6`).
- **Traefik generators** (`internal/traefik`): typed generator producing Traefik v3 static (`traefik.yml`), global dynamic (`00-global.yml`), and per-app dynamic (`app-<name>.yml`, `app-<name>-verify.yml`) YAML configurations. Implements the full middleware model (redirects, basic auth, IP allowlist, body limit, headers, compress, strip prefix, rate limit), ACME certificate resolver, and verify router token isolation (`APP-2`–`APP-4`, `APP-10`, `APP-11`, `TLS-1`, `TLS-4`).
- **Startup reconciliation** (`internal/reconciler`, `DEP-10`): daemon startup hook and `dermaga reconcile` CLI subcommand. Removes orphaned container units and Traefik configs, re-renders missing units and configs for active releases, starts stopped live units, cleans up leftover verify routers, and preserves foreign unmanaged files.
- **Store models and methods** (`internal/store/apps.go`): CRUD operations and queries for applications, domains, deployments, and active app records with nullable timestamp scanning.
- **Automated VM test suites**:
  - `test/vm/test_quadlet_dryrun.sh`: dry-run validation of generated Quadlet units against Podman 5's `podman-user-generator` and `systemd-analyze --user verify` on `dermaga-vm`, including negative controls with malformed syntax.
  - `test/vm/test_traefik_configs.sh`: dynamic validation using a throwaway Traefik container pinned to `docker.io/library/traefik:v3.7@sha256:44b61e76a251fe586d17d881fc900452d0a7b4a4b08c97ce6eac86d45b4c8b9d` on non-colliding ports (`18080`, `18443`, `18088`), asserting API router/middleware status and behavioral curl responses (host routing, strip prefix, 301 redirects, basic auth 401/200, IP allowlist 403, body size 200/413, security headers, verify router isolation), with negative controls.
  - `test/vm/test_reconciliation.sh`: scenario test on `dermaga-vm` verifying real orphan removal, missing file re-rendering, stopped unit activation, leftover verify router cleanup, foreign file preservation, and database access failure negative control.
- **Architectural decisions**: recorded `DEC-15` (systemd unit syntax injection escaping and validation), `DEC-16` (switch routing with priority 10000 and universal ACME), and `DEC-17` (explicit ownership markers and safe startup reconciliation) in `docs/ARCHITECTURE.md`.

### Changed

- Hardened Quadlet INI rendering against systemd unit syntax injection: escapes `%` to `%%` in free-text fields (such as `HealthCmd`) to prevent specifier expansion, and strictly rejects trailing backslashes `\` across all keys to prevent line continuation. Rejects newlines, carriage returns, and null bytes across all fields (`SEC-16`–`SEC-19`).
- Pinned reference security headers for `TestDefaultHeadersMatchVPSSetup` directly from `vps-setup.sh` (commit `8fe4cb1aa647a7d7c44710a72bc85000e4d80ef6`) in `internal/traefik/testdata/vps-setup-headers.golden` (`REL-8`).

## [0.1.4] - 2026-11-16

### Fixed

- Fixed dark mode in web panel by configuring `@custom-variant dark (&:where(.dark, .dark *));` in `ui/src/app.css` to support class-based theme toggling alongside Tailwind CSS v4's default media-query variant.
- Prevented flash of wrong theme on page load by adding a synchronous inline `<head>` script in `ui/src/app.html` that checks `localStorage.theme` and falls back to system preference.
- Fixed WCAG AA contrast compliance across light and dark modes: adjusted metric green text to `text-emerald-700` (`#047857`, 4.93:1) on light and `dark:text-emerald-400` (`#34d399`, 8.08:1) on dark; added `dark:text-stone-400` for secondary text on dark surfaces (5.9:1).
- Fixed accessibility violation on Audit Log table horizontal scroll container by adding `role="region" aria-label="Audit log table" tabindex="0"` (`scrollable-region-focusable`).

### Added

- Pinned and integrated `@axe-core/playwright@4.14.0` in `ui/package.json` for automated WCAG 2.1 Level AA testing on live rendered DOM across all views, themes, and viewports.
- Added computed background verification in Playwright E2E asserting rendered sRGB colors (`rgb(12, 10, 9)` body, `rgb(28, 25, 23)` cards) via canvas 2D context resolution.
- Recorded architectural decision `DEC-14` in `docs/ARCHITECTURE.md`.
- Updated deployment and capture scripts to verify real VM dark mode and live Axe contrast on `dermaga-vm`.

### Removed

- Removed static Python contrast calculation script `scripts/check_contrast.py` in favor of live browser DOM analysis with Axe.

## [0.1.3] - 2026-11-16

### Added

- Official Dermaga logo (`ui/static/logo.svg`) incorporated from the project's earlier design assets.
- High-resolution favicons (`favicon.png` 32x32, `favicon-16x16.png` 16x16, and `favicon.svg`) generated reproducibly via ImageMagick (`docs/SETUP.md` §6.7).
- Brand-derived design tokens in `ui/src/app.css` (`--brand-primary`, `--brand-hover`, `--brand-active`, `--brand-ring`, `--brand-accent`, `--brand-navy`, `--brand-text`, `--brand-badge-*`, `--brand-btn-text`) mapped into Tailwind v4 `@theme`.
- Automated contrast verification script `scripts/check_contrast.py` verifying all 17 text/background and focus-ring color pairings meet or exceed WCAG 2.1 Level AA (`NFR-7`).
- Comprehensive browser journey screenshots in light and dark modes across desktop (1280x800) and narrow (375x667) viewports in `docs/evidence/M1/brand/`.
- Architectural decision `DEC-13` recorded in `docs/ARCHITECTURE.md`.

### Changed

- Replaced panel header "D" placeholder with official SVG logo and updated alt text.
- Replaced login card icon with official SVG logo, and replaced default button colors with brand primary tokens.
- Replaced teal accent classes across Dashboard and Audit Log views with brand tokens (`text-brand-text`, `bg-brand-badge-bg`, `text-brand-badge-text`, `focus:ring-brand-ring`).
- Updated `make test-browser` target in `Makefile` to depend on `build` to guarantee tested binaries reflect current UI builds.

## [0.1.2] - 2026-11-16

### Added

- Added comprehensive unit tests in `cmd/dermaga/main_test.go` covering CLI recovery commands, non-TTY and TTY input paths, short and empty password rejections, and dynamic SSH connection detection.
- Added automated measurement script `test/vm/measure_nfr2.sh` to measure fresh-start idle RSS, post-login peak RSS, and 10-minute settled idle RSS on `dermaga-vm`.
- Documented architectural decision `DEC-12` in `docs/ARCHITECTURE.md` establishing Option C for NFR-2 idle RSS budget and RFC 9106 Option 2 Argon2id parameters.

### Changed

- Updated Argon2id parameters to RFC 9106 §4 Second Recommended Option (`t=3, m=64 MiB, p=4`, 128-bit salt, 256-bit tag size) in `internal/auth/auth.go`.
- Pinned `actions/checkout` in GitHub Actions CI workflow to `actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1` (`v7.0.1`), eliminating Node.js 20 deprecation warnings.
- Removed `--password` flag from `dermaga admin set-password` in favor of interactive prompt with hidden input and confirmation on TTY, or single-line stdin on non-TTY.
- Updated `dermaga panel` to dynamically derive SSH connection details (`$SSH_CONNECTION`, daemon configuration, or port 22 fallback) and detect private/loopback/CGNAT addresses.
- Updated non-release version fallback default to `"dev"` when built without `-ldflags` (`main.Version`).

### Fixed

- Included and verified `cmd/dermaga/main_test.go` across clean builds and tests.
- Updated `test/vm/seed.sh` to pipe demo password to stdin and store it in `~/.config/dermaga/demo_password` (mode 0600) without exposing password strings in script logs.

## [0.1.1] - 2026-11-16

### Fixed

- Fixed build failure from a clean clone where unanchored `dermaga` in `.gitignore` omitted `cmd/dermaga/main.go`.
- Fixed `make check` failure on fresh clone by ordering static UI dist generation before Go linting, vet, and testing.
- Fixed broken CI workflow by pinning the Debian Trixie Slim container image multi-arch index digest (`sha256:a72b4433de1cf7d6bae0c4cee74d0547f58601a643b3375f070c51600d63b6b2`), aligning Go with Go 1.26.11, pinning Bun 1.4.2 sha256, and installing missing `file` utility.
- Fixed `SEC-3` Origin validation on mutating requests by removing fallback to `Referer` header.
- Added missing time filtering (`since`, `until`) and app filtering to Audit Logs API and UI (`AUD-2`).
- Removed hard-coded placeholder UI text ("WAL mode", "0600 mode encrypted", speculative "Configured Applications" card) to ensure the UI renders only server-backed state.
- Fixed version display in web panel to show exact server version without duplicate "v" prefix.
- Hardened `make vulncheck` by strictly validating `bun audit` against documented accepted advisories (`GHSA-gcqx-w48m-w2h4`) instead of swallowing errors.
- Documented atomic binary replacement procedure in `docs/SETUP.md` to prevent Linux `ETXTBSY` ("Text file busy") errors during updates.
- Added `test/vm/seed.sh` and `test/vm/m1_check.sh` for idempotent VM demo seeding and verification.
- Corrected documentation discrepancies in `docs/evidence/M1/EVIDENCE.md` regarding Go version (Go 1.26) and session idle timeout (12h).

## [0.1.0] - 2026-11-16

### Added

- Core daemon listening on `127.0.0.1:7070` with root refusal (`SEC-1`).
- DNS rebinding protection (421 Misdirected Request) and foreign Origin protection (403 Forbidden) (`SEC-3`).
- Strict HttpOnly session cookies (`SEC-7`) and timeout headers (`SEC-15`).
- Admin authentication with Argon2id password hashing, progressive rate limiting, and idle/absolute session expiration (`ADM-1`, `ADM-2`, `ADM-3`).
- Recovery commands `dermaga admin set-password` and `dermaga admin totp disable` communicating over a 0600 Unix socket with direct SQLite fallback (`SRV-1`, `SRV-2`).
- `dermaga panel` CLI helper to print SSH local port-forwarding instructions (`SRV-1`).
- AES-256-GCM encryption at rest for secrets under master key with column-bound AAD.
- SQLite database store with WAL mode, foreign keys, embedded schema migrations, and audit logging (`AUD-1`, `AUD-2`).
- Embedded SvelteKit 3 and Tailwind v4 single-page application within the static Go binary.
- Web panel pages: Login, Dashboard showing real daemon status and system telemetry, and Audit Log viewer.
- Ported `hook-relay` and `probe` tools from M0 spikes into the binary.
- Multi-architecture build targets (`linux/amd64` and `linux/arm64`) with automated CI pipeline.
