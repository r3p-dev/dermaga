# Apps and deploys

An **app** is one container built from a GitHub repo or pulled from a public container image, listening on one port, reachable on one or more domains or only inside the server (`NET-2`). Apps without volumes are stateless and deploy with zero downtime (blue-green); apps with named volumes, and internal-only apps, deploy with the recreate strategy.

---

## 0. Projects (`PRJ`)

A **project** groups related apps under one name. In `0.x` each project has one hidden `production`
environment; an environments UI is deferred.

- **PRJ-1 Default project**: A project named `Default` is created on install and on upgrade, can be
  renamed, and can never be deleted; it is where apps go when no project is chosen.
- **PRJ-2 Names per project**: A name is unique inside its project, over apps and databases together (`DB-3`, `SEC-17`);
  two projects may each have a `web`. Units, containers, images, Git mirrors and Traefik route files use a second name
  that is unique on the whole server and never changes: `web` for the first one, `web-2` for the next. It is shown only
  under **Technical details**.
- **PRJ-3 Create and rename**: The user can create a project with a unique name and optional
  description, and rename any project (including `Default`). Each project has one of six
  colours, which its tiles show.
- **PRJ-4 Delete only when empty**: A project other than `Default` can be deleted only when it has
  no apps and no databases, with typed confirmation of its name (`UI-6`). Attempting to delete `Default` or a
  non-empty project is refused with a clear message.
- **PRJ-5 Move an app**: An app can be moved to another project from its settings. It then belongs to the other
  project's network (`NET-1`): it loses its links to databases and its references to parts of the old project, and gets
  the shared variables of the new one. The dialog names every connection it will lose, and the apps that use it, before
  anything changes. A running app starts as a fresh copy in the new project, without a build and with its domains. When
  that copy does not come online, the whole move is undone, links and references included, and the panel says which
  connection was missing. A stopped app moves without a copy, so it can be connected first and then started. A name that
  the other project already has is refused.
- **PRJ-6 Project page and navigation**: `/` lists projects with their service counts and server
  status summary. Each project page (`/projects/[id]`) shows service cards (status, primary domain,
  last deploy) and a **New app** action pre-selected to that project. Projects are reachable from
  the sidebar, breadcrumbs (`Projects / <Project> / <App>`) and `Cmd/Ctrl+K`.
- **PRJ-7 Project variables**: Each project supports shared environment variables (runtime and optional
  build-time) that apply to every **app** in the project on its next deploy (not databases). On a key
  collision, the app's own variable wins. In the app's **Variables** tab, inherited variables show the
  source `"Project variable"`.
- **PRJ-8 Project variable encryption & rollback**: Project variables are encrypted at rest with
  AES-256-GCM bound to their column, versioned (append-only, no table rebuilds), and never returned in
  plaintext by list/detail endpoints. Every release snapshots the effective project variable version
  alongside the app's own env version so rollback restores them.
- **PRJ-9 Project variable editing & copy**: Creating, editing, deleting, or bulk-saving a project
  variable uses optimistic version checking (`409` on mismatch) and returns the list of affected apps so
  the panel can ask whether to redeploy them. Per row, the panel offers only **Copy** (audited
  `secret_copy` without rendering the value), **Edit** (without showing the current value), and
  **Delete**. No Reveal button exists anywhere.

## 1. GitHub App (`GHA`)

- **GHA-1** **Settings → GitHub → Connect GitHub** creates one private GitHub App for this server with
  GitHub's manifest flow. Every redirect lands on `https://<panel domain>`. Includes a `state` parameter against CSRF. Exchanges the `code` via
  `POST /app-manifests/{code}/conversions` immediately upon receipt. Immediately after conversion, the
  panel generates a cryptographically secure 32-byte webhook secret and configures the App's webhook URL
  and secret via `PATCH /app/hook/config` using the App JWT (`content_type: "json"`). (GitHub App
  manifest `hook_attributes` only accepts `url` and `active`, not a pre-defined secret; `PATCH /app/hook/config`
  is GitHub's official API to set and rotate the webhook secret). The panel explains each GitHub screen
  before the user sees it.
- **GHA-2** Minimum permissions: Contents read, Metadata read. Events: push, plus the installation
  events.
- **GHA-3** After creating the App, the user installs it on their account or organisation and picks the
  repositories it may read. The panel can send them back to GitHub at any time to change that choice.
- **GHA-4** The App's private key and webhook secret are stored encrypted.
- **GHA-5** Access tokens are requested per fetch, scoped to one repository, kept in memory only;
  never in a URL, a process argument, a file, a log or the database.
- **GHA-6** Settings → GitHub shows the App, its installations and the repos it can see, and offers
  **Disconnect** (deletes the stored key and explains how to delete the App on GitHub too). Apps keep
  serving their live release; new deploys are refused with a clear message until GitHub is connected
  again.
- **GHA-7** Uninstalling, suspending or removing a repo from the App on GitHub is reflected in the
  panel; affected apps show that they can no longer deploy.
- **GHA-8** Pushes arrive through **one webhook for the whole server** at the canonical static path
  `/hooks/github-app` on the panel domain (`INST-13`). Signed with HMAC `X-Hub-Signature-256` (verified
  in constant time against the secret configured via `PATCH /app/hook/config`, `GHA-1`). Rejects every
  method except POST, bounded read (`http.MaxBytesReader`) capping request body at 25 MiB (matching
  GitHub's maximum payload size), answers unknown events with 2xx and ignores them. The panel shows
  whether the last delivery arrived and when.
- **GHA-9** **Hook-domain removal.** On a server that has a hook domain, the panel asks for a panel
  domain and suggests the hook domain. Moving the webhook is all-or-nothing: the App's webhook URL
  changes only after the panel route is proven, and the old hook route is removed only after GitHub
  accepts the new URL; apps keep serving throughout. An App created before this change keeps
  `localhost:7070` as its setup and callback URLs (GitHub's API cannot change them): the panel shows a
  one-time notice with a direct link to the App's settings page on GitHub and the exact URLs to paste.

## 2. New app wizard (`WIZ`)

- **WIZ-1** Pick a repository from the ones the App can see. If the list is empty, explain how to
  grant access on GitHub and link there.
- **WIZ-2** Pick a branch (default branch preselected).
- **WIZ-3** dermaga reads the repo via the GitHub REST API using the installation token (git tree and
  file contents; no clone prior to deploy). Looks for `Containerfile` and `Dockerfile` at the root and
  in reasonable subfolders; suggests the file path, build context and the first `EXPOSE`d port. If there
  is no `EXPOSE` or it uses a variable (e.g. `EXPOSE $PORT`), the port field is left empty and required,
  with helper text explaining what a port is and common examples (Bun/Node 3000, Go 8080, nginx 80). If
  `.gitmodules` or `filter=lfs` in `.gitattributes` is detected, shows a clear warning that Git
  submodules and Git LFS are not supported in v1.0.0 and the build may fail or be incomplete. No
  Containerfile → say so and link to a short guide with examples for common frameworks.
- **WIZ-4** Port, health check path (recommended, with why), environment variables (`APP-1`), domain
  with a DNS check showing the exact record to create (`APP-2`).
- **WIZ-5** Deploy → live build log → success with the live URL, or a clear error with what to do next. Apps can also be created without deploying (`skip_deploy: true`, default on for image apps and off for GitHub apps); the app shows **Not deployed yet** with a **Deploy** button (`POST /api/apps/{id}/deploy`) that resolves an unpinned image digest on that first deploy.
- **WIZ-6** The wizard sends only values the server accepts, and shows server errors next to their
  field.

## 3. App settings (`APP`)

App page tabs: **Overview · Deployments · Logs · Variables · Domains · Volumes · Scheduled · Advanced** (Network, Start command, Headers &
Middleware, Health, Resources, Build/Source, Auto-deploy, Project, and Danger zone live under **Advanced**).

- **APP-1 Variables**: add, edit, remove environment variables. Each variable is available at **runtime**,
  at **build time**, or both (frameworks such as Astro, SvelteKit and Vite read `PUBLIC_*` / `VITE_*`
  variables during the build). Values hidden by default (`UI-5`). Changes take effect on the next
  deploy, and the panel says so and offers to redeploy. Note: build-time variables are passed as
  `--build-arg` and can end up embedded in the image and client bundles (build secrets via `--secret`
  mounts are deferred to v1.1); secrets must not be set as build-time variables. A release stores an
  encrypted snapshot of its runtime configuration (env, port, health check, command); rolling back uses
  that release's snapshot without modifying the panel's current environment config.
- **APP-2 Domains**: primary domain, aliases, redirect aliases → primary (301), `www` ↔ apex redirect,
  optional path prefix with prefix stripping. A host belongs to at most one app. The panel domain
  (`INST-13`) is reserved and cannot be assigned to any app. Each domain
  shows its DNS check and its certificate status (`TLS-3`). An internal-only app (`NET-2`) has no domains.
- **APP-3 Security headers**: defaults equal `vps-setup.sh`'s (HSTS, nosniff, frame options, referrer
  policy, `Permissions-Policy`, strip `Server`/`X-Powered-By`). Per app: turn all off, remove single
  defaults, add or replace custom headers (e.g. a CSP) as key/value rows. A preview of the effective
  header set.
- **APP-4 Middleware**: compression on/off; rate limit (average, burst, off); basic auth users
  (password typed in the form, hashed by the server); IP allowlist (CIDR rows, validated); max request
  body size.
- **APP-5 Health**: HTTP path (recommended), or the image's own health command, or none (with a
  visible warning that zero downtime cannot be guaranteed). Start timeout and required consecutive
  successes.
- **APP-6 Resources**: memory, CPU and pids limits (global defaults prefilled), optional read-only root
  filesystem, extra capabilities (default: all dropped).
- **APP-7 Build**: branch, Containerfile path, build context.
- **APP-8 Auto-deploy**: on/off; watch paths (deploy only if the push touched matching files; if the
  push lists no files, deploy anyway).
- **APP-9 Danger zone**: remove the app (containers, images, route, certificates' routers, mirror),
  with typed confirmation.
- **APP-10 Route changes are safe**: saving domains, headers or middleware applies the new route and
  checks through Traefik that it is live; if not, the previous route and settings are restored and the
  error is shown. The app is not restarted.
- **APP-11 Global defaults** (Settings → Defaults): memory/CPU/pids limits, security headers and rate
  limit used for new apps and for apps that don't override them.
- **APP-12 Start command** (Advanced → General): optional; replaces the image's default command (Containerfile `CMD`,
  not `ENTRYPOINT`). Typed as one line and split like a shell line (quotes, backslash) into arguments; no shell runs (no
  pipes, `$VARIABLES`, globbing); at most 4096 bytes and 64 arguments, no control characters, no empty argument
  (`''`: Quadlet drops it). Empty means the image default, which the panel shows when the image declares one. Takes
  effect on the next deploy and is part of the release's runtime snapshot (`APP-1`), so a rollback runs the release's
  own command.
- **APP-14 Release command** (Advanced → General): optional one-off command (same parsing and validation rules as
  `APP-12`, no shell) run with the new image, the release env file (0600), the same network (`quadlet.EffectiveNetwork`),
  the app's limits (`--memory`, `--cpus`, `--pids-limit`), and dermaga labels, with **no volumes mounted**, before
  traffic switches (blue-green) or the old container stops (recreate). Default timeout 10 minutes; non-zero exit or
  timeout fails the release, keeps the old release running, removes the release container, and stores capped/masked
  output (200 lines / 64 KiB) in `deployments.startup_logs`. **Rollback never runs the release command.**
- **APP-13 Variable references**: A variable's value may be a reference to another service in the same project instead
  of typed text (a part of another project is refused, because it has another network): a database's `host`, `port`, `user`, `password`, `database`, `url`, or an app's `internal address`,
  `host`, `port` (`NET-1`). **Insert reference** lists them. References are resolved at deploy time into that release's
  environment (never into the build), so a new database password reaches the app on its next deploy, and a rollback
  restores the release's own resolved values (`DEP-4`). A referenced password is masked like the app's own secrets
  (`DEP-8`) and copied only through **Copy** (`secret_copy`, `UI-5`). A service that other services reference cannot be deleted; the
  refusal names them. A reference whose target no longer exists stops the deploy with that reason.
- **APP-15 `.env.example` import**: Through the connected GitHub App (read-only `contents: read`; repo is
  never written), the panel reads `.env.example` from an app's repository at its branch for **Add service**
  and **Import .env.example**. Example values are returned prefilled and editable; empty keys stay empty and
  are marked "needs a value". Keys already set are left alone unless chosen. Missing `.env.example` returns
  a calm empty state (`found: false`). Example values are never logged.
- **APP-16 Bulk paste**: On **Add service** and **Variables** (app and project), **Bulk paste** parses
  `KEY=value` lines (supporting `#` comments, blank lines, optional `export ` prefix, and single/double
  quotes), previews new keys, conflicts/replaces, skipped comments, and errors, then saves valid entries
  in one `PUT` request with `mode: "merge"` and optimistic version checking (`409` on mismatch).
- **APP-17 Rename**: An app can be renamed, and can say in up to 60 characters what it does. Its containers,
  units and files keep the first name; the running version starts as a fresh copy that answers to the new
  internal address. When that copy does not come online, the app gets its old name back and Activity says so. The
  first address and variables that refer to the app keep working. A new app cannot take either name.

## 3a. Networking (`NET`)

- **NET-1 A network per project**: Each project has its own network, closed to the other projects. Every app and every
  database is in it under its name, and only the other parts of the project reach it there (`http://<name>:<port>` for an
  app, `<name>:5432` for a database). A public app is also in the network `web`, without a name, because Traefik is there;
  internal-only apps and databases are not in `web`, so no other project reaches them. **Exception:** public apps of
  different projects can reach each other directly in `web`, by address and by container name (`app-<name>-r<N>`), on every
  port and past Traefik with its basic auth. An app that others must not reach should be internal-only, and an app with
  something to protect needs its own sign-in (`docs/THREAT-MODEL.md` §4). The name stays the same across deploys, restarts, rollbacks and
  recreates. The Overview shows the internal address with **Copy** and says that the other parts of the project reach it
  there. During a blue-green switch both releases answer to the name until the old one stops; internal-only apps and apps
  with volumes never overlap (recreate). Links and references to another project are refused, with the reason. The daemon
  checks at every start that each project's network is really closed to the others, and the panel's health checks say so
  when one is not.
  - **Upgrade from a version with one network**: every part first joins its project's network and stays in `web`. After the
    update has succeeded, dermaga looks for links between projects: in variables and start commands, and for at least 10
    minutes in the open connections. Then the projects leave `web` one at a time, without a restart or a build. A project
    with a link to another one stays as it is, and its page names both sides and what to do; **Try again** looks once more.
    A project where a step fails goes back into `web`, and the others go on. A stop in the middle continues at the next
    start; when the server shuts down while a project leaves `web`, that project can first go back to sharing it, and then
    leaves by itself after a new look of ten minutes. `dermaga update rollback` puts everything back in `web` first and changes nothing when that fails.
- **NET-2 Internal only**: An app can be created, or switched in Advanced → Network, to **Internal only**: no domains,
  no Traefik route, no certificate, not reachable from the internet. It deploys with the recreate strategy (there is no
  Traefik route to verify a switch through) and shows the expected interruption like `VOL-7`. Switching a public app to
  internal only removes its domains and route after a typed confirmation; switching back needs a domain (`APP-2`).
- **NET-3 Names that cannot be addresses**: A name is unique per project (`PRJ-2`). Service names that would collide with
  another container's DNS name are refused for new apps and databases, in every project: names starting with `app-`, `db-`, `vol-` or `dg-`, and `hook-relay`, `traefik`,
  `pebble` (in addition to `SEC-17`'s reserved names). An existing app or database whose name collides gets no alias,
  and its Overview says why. While a project still shares the network of before `v0.18.0`, the names its parts had then
  stay taken in every other project, and the refusal names that project.

## 4. HTTPS (`TLS`)

Traefik issues and renews certificates (ACME, Let's Encrypt); dermaga configures it and shows the
result.

- **TLS-1** Every domain of every app gets a certificate automatically, with no setting to fill in. HTTP
  redirects to HTTPS.
- **TLS-2** Before a domain is saved, dermaga checks that its DNS points to this server, and explains
  the exact record when it doesn't. A domain can still be saved with a warning (DNS may be
  propagating); the certificate is then requested once DNS is right.
- **TLS-3** Each domain shows its certificate status: active (with expiry date), waiting for DNS,
  or failed (with Let's Encrypt's reason in plain words and what to do).
- **TLS-4** Renewal is automatic; a certificate close to expiry that failed to renew shows as a warning
  on the dashboard and in `doctor`.
- **TLS-5** The panel domain gets its certificate the same way, requested as soon as the installer
  starts dermaga.

## 5. Deploys (`DEP`)

Triggers: push (auto-deploy), **Redeploy** button (latest commit of the branch, or a chosen commit),
**Rollback** button.

- **DEP-1** **Zero downtime**: the new release starts next to the old one. If a health check is
  configured, it must become healthy; if health check is "none", the candidate counts as ready once the
  container is running and has not exited or restarted for a 5-second stability window. The route
  switch is verified through Traefik, then the old one drains (grace 10 s) and stops.
- **DEP-2** **A failed deploy changes nothing visible**: the candidate is removed, the live release
  keeps serving, the deployment shows `failed` with the reason.
- **DEP-3** A **first deploy** that fails leaves nothing running and no route.
- **DEP-4** **Rollback** to any of the last 5 releases uses the existing image and the historical
  runtime configuration snapshot taken at deploy time (no rebuild, no change to the panel's current
  environment settings), with zero downtime, in < 10 s. Routing (domains, headers, middleware) remains
  app-level and active. The rollback UI explains that runtime env returns to the release's snapshot
  state and flags differences from the panel's current env (variable names only, never secret values).
- **DEP-5** One build at a time server-wide. A running build continues until live (or failure). The queue
  holds at most one trigger per app, the newest; older queued triggers become `superseded`. When the
  running build finishes, the queued trigger is processed. Example: if release A is building and push B
  arrives, B is queued; if push C arrives while A is still building, C supersedes B in the queue; when A
  finishes, C starts building. A running build is cancelled only by an explicit user action (`DEP-6`).
- **DEP-6** **Cancel** a queued or running build from the panel; the live release is untouched.
- **DEP-7** Builds have limits: default 2 GiB memory, 2 CPUs, 20 min timeout, all configurable.
- **DEP-8** Build logs stream live; secrets (env values, tokens) are masked.
- **DEP-9** Deployment statuses: `queued → building → starting → healthy → live`, or `failed`,
  `cancelled`, `rolled_back`, `superseded`. The list shows trigger, commit SHA and message, duration,
  and the log. On a failed start (when not cancelled), dermaga captures up to 200 lines / 64 KiB of the candidate
  container's journal (masked with the release secrets masker) before cleanup and displays it on the deployment page.
- **DEP-10** After a daemon crash or reboot, dermaga repairs itself on start: exactly one live release
  and one route per app; anything it does not own is reported, never touched.

## 6. Logs (`LOG`)

- **LOG-1** Runtime logs per app, live (follow) and the last N lines.
- **LOG-2** Build logs per deployment, live while building, kept with the deployment.

## 7. Image sources (`IMG`)

- **IMG-1 Public registries only**: An app may use a public container image from an HTTPS OCI registry (such as Docker Hub, `ghcr.io`, or `quay.io`) instead of a GitHub repository. Private registry credentials are out of scope for `0.x`.
- **IMG-2 Image reference and digest pinning**: An image reference must specify a tag or `@sha256:` digest (bare names like `nginx:1.27` normalize to `docker.io/library/nginx:1.27`; bare references without a tag or digest are rejected). On creation and whenever the reference changes, dermaga resolves and pins the exact `@sha256:` index digest from the registry and displays both the tag and pinned digest.
- **IMG-3 Picking up a new image**: dermaga never polls registries automatically (`NFR-8`). **Redeploy** always deploys the app's currently pinned digest (reproducible). Only clicking **Check for new digest** re-resolves the tag against the registry, showing the `old → new` digest so the user can choose to deploy it. **Rollback** deploys the target release's own pinned digest; if that image was pruned locally (`DISK-1`), dermaga re-pulls it by digest with the same retry/backoff.
- **IMG-4 Port, health check, and env**: Image apps require a listening HTTP port (prefilled from the image's single `EXPOSE`d port if present, otherwise required) and a health check (`APP-5`). Only runtime environment variables (`APP-1`) apply; build-time variables and auto-deploy (`APP-8`) are disabled and hidden. An image app may replace the image's command (`APP-12`).
- **IMG-5 Project page, wizard, and settings**: The new-app wizard offers **GitHub repository** or **Public container image** as the source. Project service cards show an `Image` badge for image apps, and **Advanced** replaces the Build section with **Source** (tag, pinned digest, and **Check for new digest**).

## 8. Volumes (`VOL`)

- **VOL-1 Create named volume**: The user can create a named Podman volume with a globally unique name (`SEC-17`). Host bind mounts are not supported.
- **VOL-2 Attach with mount path**: A volume can be attached to **at most one app** at a unique absolute container path (excluding reserved system paths such as `/`, `/etc`, `/proc`, `/sys`, `/dev`, `/run`, `/usr`, `/bin`, `/sbin`, `/lib`). Attaching a volume that is already attached to another app is refused with a clear message naming that app. Attaching writes the Quadlet `.volume` unit, runs `systemctl --user daemon-reload`, and starts the volume service idempotently so files can be uploaded before the first deploy. Attaching or detaching takes effect on the next deploy.
- **VOL-3 Detach**: Detaching a volume removes the mount from the app's configuration while keeping the volume and its data intact on disk.
- **VOL-4 Delete only when detached**: A volume can be deleted only when no app has it attached, with typed confirmation of its name (`UI-6`). Deleting an attached volume is refused with a clear message naming the app.
- **VOL-5 Visibility and disk protection**: Each volume displays its current on-disk size and attached app/mount path. Automatic and manual disk cleanup (`DISK-1`, `DISK-3`) never prune or delete volumes.
- **VOL-6 App deletion keeps volumes by default**: Removing an app (`APP-9`) detaches and keeps its volumes by default. Attached volumes are deleted with the app only if the user explicitly checks **Also delete attached volumes** in the confirmation dialog.
- **VOL-7 Recreate strategy and rollback**: Apps with one or more attached volumes deploy using the **recreate** strategy instead of blue-green: the new image is built or pulled while the live container continues serving, then the old container is stopped and the new container starts. Before any deploy or rollback of a volume app, the panel shows an explicit downtime warning stating the expected interruption window based on measured host stop+start timing (recorded in `EVIDENCE.md`). Rolling back a volume app restores the release's image and runtime configuration snapshot (`DEP-4`), not the data inside its volumes; the rollback dialog states this explicitly.
- **VOL-8 Read-only mount**: An attachment is **read and write** (default) or **read-only in container**. Read-only
  affects only the container; **Upload files** (`VOL-9`) still writes into the volume.
- **VOL-9 Upload files**: The Volumes tab of an app offers **Upload files** into an attached volume: one `.tar` or
  `.tar.gz` archive (extracted; gzip is decompressed while streaming) or single files, into an optional folder inside
  the volume, replacing or keeping files that exist.
  - Resumable: the browser sends parts of at most 10 MiB, each with its SHA-256; the server keeps the received bytes,
    answers with the next offset, and the upload continues after a dropped connection or a page reload (choose the same
    file: same name, size and modification time). A part that the proxy's 60 s read limit cuts off is sent again
    smaller, down to 1 MiB. **Pause** and **Cancel** at any time; an upload untouched for 24 hours is removed.
  - Streamed to disk, never held in memory. Before it starts, free disk must exceed the file size plus the `DISK`
    reserve; before every part, and while extracting, free disk must stay above the `DISK` reserve (the unpacked size of
    a `.tar.gz` is known only while extracting); otherwise it stops with the numbers and leaves the volume unchanged.
  - One upload per volume at a time; not while the app is being deployed, deleted or detached from it (the app's lock).
  - Archive entries are refused, and nothing is written, if their path is absolute, contains `..`, leaves the target
    folder (also through a symlink), or is a hard link outside the archive, a device, a FIFO or a socket; set-user-ID
    and set-group-ID bits are cleared. Every file is written under a temporary name and renamed into place, so a running
    app never reads half a file. Files get the owner of the volume's top folder (the container user).
  - The app keeps running. **Restart <app> after upload** (ticked by default when it is running) restarts it once at
    the end so it loads the new files, with the expected interruption (`VOL-7`).
  - Audited: start, completed or cancelled, bytes, number of files, target folder; never file contents.
- **VOL-10 Download volume**: An app's volume can be downloaded as a `.tar.gz` streamed to the browser, like **Download
  dump** (`DB-7`): nothing is written to the server's disk, one download per volume at a time, audited at its start and
  end (bytes), and a download that fails midway must not look complete. The app keeps running, so files it writes
  meanwhile may be caught half-written; the panel says so. A database's data volume has no Download volume (use
  **Download dump**).

## 9. Databases (`DB`)

A **database** is one managed PostgreSQL container with its own volume. Only apps on this server can reach it.
MariaDB and Valkey are planned (later milestone, `docs/PLAN.md`) and are not requirements of 0.15.0; names, routes
and the data model are engine-neutral so they fit in later.

- **DB-1 Engine and versions**: PostgreSQL 18 (default), 19, 17 and 16 from `docker.io/library/postgres`, each pinned by
  tag and multi-arch index digest in dermaga (`docs/DEPENDENCIES.md` §3).
- **DB-2 Custom image**: A PostgreSQL-compatible public image can be used instead, for example
  `postgis/postgis:18-3.6` or `pgvector/pgvector:pg18`; PostGIS is not a separate type. A tag or digest is required and
  pinned like any image source (`IMG-2`). The image must declare `PG_MAJOR` in its configuration, otherwise it is refused
  with that reason; the major version is stored. Also refused, with the reason: an image without a build for this
  server's architecture (the message names those it has), and one whose `PGDATA` is outside the data volume, because its
  data would be lost when the container is recreated. The database counts as created only once the image has started with the
  official `POSTGRES_*` settings and answers `pg_isready`.
- **DB-3 Create**: From the project page: version or custom image; a name that is unique in its project across apps **and** databases, at
  most 24 characters (its volume name must also fit `SEC-17`); optional database name (default `app`) and username
  (default `dermaga`). dermaga generates the password (32 random bytes as hex, so URLs need no escaping; never empty). Names cannot be changed later. Data
  lives in a dedicated volume, `db-<name>-data` (with the name that is unique on the server, `PRJ-2`). While the database exists, that volume cannot be attached to an app or
  deleted as a volume. If a volume with that name already exists, creation is refused and says which volume to delete or
  to choose another name.
- **DB-4 Credentials**: Encrypted at rest, hidden by default, never revealed in the UI. **Copy** fetches a
  single credential field (`password` or `url`) or variable via an explicit audited endpoint
  (`secret_copy`, `UI-5`) without rendering the value. Credentials never appear in logs, command
  arguments, `podman inspect` of the database container, list responses or audit details.
- **DB-5 Database page**, tabs:
  - **Overview**: status, start and restart, whether the data is safe (a good, recent backup on another place), the
    linked apps with connect and disconnect, the space it uses, and what is needed to connect by hand (copy only, no
    reveal). Version, digest, container and volume names are under **Technical details**.
  - **Backups**: the schedule, the place, the runs, back up now and restore.
  - **Bring data in**: a file into the database (`DB-10`), and **Download raw files** (`VOL-10`). **Download a copy**
    (`DB-7`) is a button on every page.
  - **Logs**: live and the last N lines, with the password masked, and how many slow queries and errors there were.
  - **Variables**: change the password (the database and its linked apps get it together, or keep the old one); extra
    runtime variables. Names the image uses for its own
    setup (`POSTGRES_*`, `PG*`) are refused there. A short note says that the generated user is a superuser of this
    database server: the official image creates it so, and extensions such as PostGIS need it.
  - **Advanced**: another image or a new digest (`DB-8`); memory, memory for caching, connections at once, CPU and pids
    limits, which go back when the database does not start with them; a port on the server's loopback address for an SSH
    tunnel, never open to the internet; stop, and delete (`DB-9`).
- **DB-6 Link to an app**: An app can be linked to at most one database per engine, in the same project (`NET-1`); a
  second link is refused, naming the linked one. Linking adds `DATABASE_URL`, `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD` and `PGDATABASE` to the app's
  **runtime** environment, never to its build. A variable the user defined with the same name wins, and the panel marks the
  linked one as shadowed. Linking and unlinking take effect on the next deploy, with a one-click **Redeploy**. Rolling an
  app back restores the variables of that release, including its database variables, not the current links; the rollback
  preview names what differs (`DEP-4`).
- **DB-7 Download dump**: For a running database, a `pg_dump` custom-format file (`.dump`, without ownership and grants)
  streamed to the browser: nothing is written to the server's disk, it stops after 15 minutes or when the browser
  disconnects. One dump runs per database at a time; a second request, or stopping, updating or deleting the database
  meanwhile, is refused. It is a `POST` with the same Origin check as every change (`SEC-3`). The audit log records the
  start and the outcome (completed or aborted, bytes), never data. A dump that fails midway must not look like a complete
  file. The panel shows the `pg_restore` command.
- **DB-8 New digest and upgrades**: **Check for new digest** re-resolves the tag. Applying it recreates the container on
  the same volume; if the new one does not become healthy, the previous digest is started again. The panel states the
  measured worst-case interruption first. The checks of `DB-2` apply again. An image with another `PG_MAJOR` is refused: create a new database, download a
  dump and restore it there.
- **DB-9 Stop and delete**: Start, stop and restart are audited. Stopping a linked database warns and names the apps.
  Deleting needs the typed name (`UI-6`) and is refused while apps are linked, naming them. The data volume and the kept
  copies are deleted too, unless **Keep the files on this server** is ticked; the dialog says so. A kept volume can be
  used by an app later (`VOL-1`).
- **DB-10 Restore dump**: The database's **Bring data in** tab restores a file into the database: a `pg_dump` custom-format file
  (`.dump`), plain SQL (`.sql`) or gzip-compressed SQL (`.sql.gz`), uploaded resumably like `VOL-9`, at most the free
  disk space minus the `DISK` reserve. Options: only one schema (custom format), and **Replace objects that already
  exist** (`--clean --if-exists`). Before it restores, dermaga takes a dump of the current data (`DB-7`'s format) and
  keeps it on the server as the database's **pre-restore dump**: only the last one, `0600`, counted in the disk check,
  downloadable from the page, deleted with the database. **Put the old data back** restores it, after the typed name; the
  data of that moment then becomes the kept dump. The restore runs as the generated user inside the
  database container (`pg_restore --no-owner --single-transaction`, or `psql -v ON_ERROR_STOP=1 --single-transaction`,
  reading the file from standard input), so a failure or **Cancel** changes nothing. It needs a running database, holds
  the database's lock (no dump, stop, update or delete meanwhile), stops after 60 minutes, keeps its output (passwords
  masked) and is audited (start, outcome, bytes, file name; never data). Linked apps keep running; the dialog says that
  requests touching the restored tables may fail until it ends. The uploaded file is deleted when the restore ends.

## 10. Scheduled jobs (`JOB`)

- **JOB-1 Jobs**: An app's **Scheduled** tab lists jobs: a name (`SEC-17`, unique per app), a command (split like
  `APP-12`, no shell), a schedule (every 15 minutes, hourly, daily at a time, weekly, a custom systemd calendar
  expression, or **Manual (Run now only)**), and a time limit (default 10 minutes, at most 24 hours). Times are in the
  server's time zone, read from the server and shown with the time in WIB (Asia/Jakarta) beside it.
- **JOB-2 Where it runs**: inside the app's live container, as the container's user, like `podman exec`, with the app's
  runtime environment; for every app, internal only or public, from GitHub or an image.
- **JOB-3 Rules**: a job never starts while its previous run is still going; a run that reaches its time limit is
  stopped and marked so; a run that is due while the app is deploying or has no live container is recorded as
  **skipped** with the reason; a run missed while the server was off runs once after it starts.
- **JOB-4 Runs**: each run records its trigger (schedule, or **Run now** by the admin), start, duration, exit code and
  the last 64 KiB of output with the app's secrets masked (`DEP-8`). The last 50 runs per job are kept.
- **JOB-5 Audit**: creating, changing and deleting a job and **Run now** are audited; scheduled runs that fail or are
  skipped appear in Activity, successful ones only in the job's run list. There are no notifications.
- **JOB-6 Lifecycle**: jobs belong to the app; deleting the app deletes its jobs and timers; a rollback does not change
  jobs. Restarting dermaga or the server keeps the schedule (systemd user timers).
- **JOB-7 Limits**: at most 20 jobs per app, one schedule per job, none more often than once a minute.
