# Apps and deploys

An **app** is one **stateless** container built from a GitHub repo, listening on one HTTP port,
reachable on one or more domains. Apps have no volumes in v1 (data belongs in an outside service until
databases and backups arrive in v1.1).

---

## 0. Projects (`PRJ`)

A **project** groups related apps under one name. In `0.x` each project has one hidden `production`
environment; an environments UI is deferred.

- **PRJ-1 Default project**: A project named `Default` is created on install and on upgrade, can be
  renamed, and can never be deleted; it is where apps go when no project is chosen.
- **PRJ-2 Global app names**: App names remain globally unique across all projects (`SEC-17`), so
  container units, Git mirrors and Traefik route files keep their existing names.
- **PRJ-3 Create and rename**: The user can create a project with a unique name and optional
  description, and rename any project (including `Default`).
- **PRJ-4 Delete only when empty**: A project other than `Default` can be deleted only when it has
  no apps, with typed confirmation of its name (`UI-6`). Attempting to delete `Default` or a
  non-empty project is refused with a clear message.
- **PRJ-5 Move an app**: An app can be moved to another project from its settings. Moving takes the
  app lock (`DEC-46`) so it cannot race a deploy, and changes only its project membership in the
  database: no rebuild, no container or Traefik restart, and no change to its domains or routes.
- **PRJ-6 Project page and navigation**: `/` lists projects with their service counts and server
  status summary. Each project page (`/projects/[id]`) shows service cards (status, primary domain,
  last deploy) and a **New app** action pre-selected to that project. Projects are reachable from
  the sidebar, breadcrumbs (`Projects / <Project> / <App>`) and `Cmd/Ctrl+K`.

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
- **WIZ-5** Deploy → live build log → success with the live URL, or a clear error with what to do next.
- **WIZ-6** The wizard sends only values the server accepts, and shows server errors next to their
  field.

## 3. App settings (`APP`)

App page tabs: **Overview · Deployments · Logs · Variables · Domains · Advanced** (Headers &
Middleware, Health, Resources, Build, Auto-deploy, Project, and Danger zone live under **Advanced**).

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
  shows its DNS check and its certificate status (`TLS-3`).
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
  and the log.
- **DEP-10** After a daemon crash or reboot, dermaga repairs itself on start: exactly one live release
  and one route per app; anything it does not own is reported, never touched.

## 6. Logs (`LOG`)

- **LOG-1** Runtime logs per app, live (follow) and the last N lines.
- **LOG-2** Build logs per deployment, live while building, kept with the deployment.
