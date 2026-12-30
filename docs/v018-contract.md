# v0.18.0 Approved PRD Additions & API Contract

Status: **Approved** (Step 1 of `v0.18.0`, UI rewrite to the canvas). Approved PRD requirements have been
folded into `docs/PRD/shared.md`, `docs/PRD/apps.md`, and `docs/PRD/server.md`.

During steps 2–4 (UI with mock mode), TypeScript contract types mirror the shapes below. In step 5,
the real Go structs in `internal/server/types.go` are written red-first and `tygo` generates the final
UI types. Where mock and real API ever differ, **the real API wins**.

---

## 1. Endpoint inventory

Every endpoint referenced by this milestone is marked **existing**, **changed**, or **new** against
`internal/server/server.go` at `v0.17.1` (`98db0bd`).

| Method & Path | Status | Notes |
| --- | --- | --- |
| `GET /api/projects` | **changed** | Adds `limit`, `offset`, `total` (keeps `projects`). |
| `GET /api/audit-logs` (v0.18 UI) | **changed** | Filters `who=you\|github\|dermaga`, `project_id`, `since`, `q` in SQL; `total` counts the filtered rows. Rows add `icon`, `title`, `note`, `where`; the answer adds `file_limit`. |
| `GET /api/audit-logs/file` | **new** | The filtered rows as CSV, at most 10,000. |
| `GET\|DELETE /api/settings/signin-blocks` | **new** | Addresses that sign-in protection blocks; `DELETE` ends the waits of the panel itself (DEC-61). |
| `GET\|PUT /api/settings/checks` | **new** | `{disk, certificates, restart}`: the automatic checks that can be turned off. |
| `GET /api/apps/{id}/picture` | **new** | The website's own picture (`image/jpeg`, `image/png` or `image/webp`), `404` when the tile shows. `picture` in an app is its address with `?v=<time>`, or `""`. |
| `GET /api/system` | **changed** | Without `disk.categories` and `pending_security_updates`, so it answers at once. |
| `GET /api/system/details` | **new** | `{categories, pending_security_updates}`: the part that waits for Podman and apt. |
| `GET /api/system/cleanup` | **new** | `{free_bytes}`: what a clean-up frees at least. |
| `POST /api/system/traefik/restart` | **new** | Restarts Traefik; `502` when it does not start again. |
| `GET /api/apps/{id}/deployments` | **changed** | Adds `limit`, `offset`, `total` (keeps `deployments`). |
| `GET /api/audit-logs` | **changed** | Already has `logs`, `total`, `limit`, `offset`; standardize clamping (`limit > 100 → 100`) and `400` on invalid values. |
| `GET /api/auth/sessions` | **changed** | Adds `limit`, `offset`, `total` (keeps `sessions`); a session has its last `ip`. |
| `GET /api/jobs/{id}/runs` | **changed** | Returns `{ runs, total, limit, offset }` (today returns bare `JobRunInfo[]`). |
| `GET /api/volumes` | **changed** | Adds `limit`, `offset`, `total` (keeps `volumes`). |
| `GET /api/databases/{id}/backups` | **changed** | Already has `runs`, `total`, `limit`, `offset`, `schedule`, `destinations`, `local_backups_bytes`, `busy_operation`; standardize clamping and `400` on invalid values. |
| `GET /api/deployments` | **new** | Global deployments list across all apps (`deployments`, `total`, `limit`, `offset`). |
| `GET /api/domains` | **new** | Global domains list across all apps (`domains`, `total`, `limit`, `offset`). |
| `GET /api/uploads` | **existing** | Returns `{ upload: UploadInfo \| null }` (single active upload for `target_kind`/`target_id`, NOT a list). |
| `GET /api/apps/{id}` | **changed** | `env` items extend `EnvVarMetadata` with `source`, `source_name`, `overridden`; adds `env_version`. |
| `PUT /api/apps/{id}/env` | **changed** | Supports `mode: "replace" \| "merge"` (bulk paste uses `merge`) and optimistic lock `version` (`409` on mismatch). Returns `{ env_version, env }`. |
| `POST /api/apps/{id}/move` | **changed** | Returns `MoveAppResponse` (`status`, `project_id`, `project_name`, `project_vars_lost`, `project_vars_gained`, `connections_lost` — names only, no rebuild), and `deployment` when a fresh copy starts in the new project (`PRJ-5`). `409` when the other project has that name. |
| `POST /api/projects/{id}/network` | **new** | Looks again whether the projects that still share `web` can leave it (`NET-1`). `202`. |
| `GET /api/projects`, `GET /api/projects/{id}` | **changed** | A project has `network`: `{own, checking, links, reason}`; a link has `from`, `to`, their projects, and `how`. |
| `POST /api/apps/{id}/env/copy` | **new** | Audited single-key clipboard copy (`scope: "runtime" \| "build_time"`), event `secret_copy`. Replaces `POST /api/apps/{id}/env/reveal` in step 5. |
| `POST /api/apps/{id}/env/reveal` | **removed** | Gone with the database pages of v0.18.0; the copy routes replace it. |
| `GET /api/projects/{id}/env` | **new** | Lists project variables (always masked) + `version` + affected apps. |
| `PUT /api/projects/{id}/env` | **new** | Single/bulk save with `mode: "replace" \| "merge"` and `version` (`409` on mismatch). |
| `DELETE /api/projects/{id}/env/{key}` | **new** | Deletes a project variable (with `?version=` or JSON body `version`, `409` on mismatch). |
| `POST /api/projects/{id}/env/copy` | **new** | Audited single-key clipboard copy (`scope: "runtime" \| "build_time"`), event `secret_copy`. |
| `POST /api/databases/{id}/copy` | **new** | Audited copy for a database credential field (`password`, `url`), event `secret_copy`. Replaces `POST /api/databases/{id}/reveal` in step 5. |
| `PATCH /api/databases/{id}` | **new** | `memory_limit`, `cpu_limit`, `pids_limit`, `cache_memory`, `max_connections`, `local_access`, `image_ref` (`""` = dermaga's own image). Restarts only when something changed, and puts the old settings back when it does not start. |
| `POST /api/databases/{id}/password` | **new** | Changes the password in PostgreSQL and in every connected app (DEC-58). |
| `POST /api/databases/{id}/raw-files` | **new** | Form post; stops the database, streams its files, starts it again. Event `db_raw_files`. |
| `POST /api/databases/{id}/put-back` | **new** | Restores the kept pre-restore dump; needs `confirm_name`. |
| `GET /api/databases/{id}/logs/summary` | **new** | `?since=today\|1h\|7d` → `{slow, slow_ms, errors}`, counted from the log. |
| `GET /api/domains` | **changed** | `project_id` and `status` filter in SQL, `total` counts the filtered rows; the panel's own address is in the list. |
| `POST /api/databases/{id}/env/copy` | **new** | Audited copy for a database extra runtime variable (`key`), event `secret_copy`. Replaces `POST /api/databases/{id}/env/reveal` in step 5. |
| `POST /api/databases/{id}/reveal` | **removed** | Gone with the database pages of v0.18.0; the copy routes replace it. |
| `POST /api/databases/{id}/env/reveal` | **removed** | Gone with the database pages of v0.18.0; the copy routes replace it. |
| `GET /api/notifications` | **new** | In-app bell feed (includes bell-only events `dns_problem` and `update_available`) + `unread_count` + pagination. |
| `POST /api/notifications/read` | **new** | Marks specific IDs or all unread notifications as read. |
| `GET /api/settings/notifications` | **new** | Returns SMTP (without password), `has_webhook` + `webhook_host` (never full URL), and per-event channel switches. |
| `PUT /api/settings/notifications` | **new** | Saves SMTP, encrypted webhook URL (validated HTTPS + SSRF-blocked), and channel switches. |
| `POST /api/settings/notifications/test` | **new** | Sends a test message over `email`, `webhook`, or `all`. |
| `GET /api/github/repos/{owner}/{repo}/env-example` | **new** | Reads `.env.example` at `?branch=&context=` via GitHub App (`contents: read`). `Cache-Control: no-store`. Returns `{ found, path, entries, skipped, invalid }`; `already_set` is always `false`. |
| `GET /api/apps/{id}/env-example` | **new** | Reads `.env.example` for the app's repo, branch, and build context (`400` for image-based apps). `Cache-Control: no-store`. `already_set` is `true` for keys owned in any scope (runtime, build_time, or reference). |

---

## 2. Pagination (`UI-9`)

- Query parameters: `?limit=<n>&offset=<m>`.
- Defaults: `limit = 25`, `offset = 0`.
- Validation:
  - `limit > 100` is **clamped to `100`**, and the response returns `limit: 100`.
  - Non-numeric `limit` or `offset`, `limit < 1`, or `offset < 0` returns **`400 Bad Request`**.
  - Applied uniformly to all paginated endpoints, including existing `GET /api/audit-logs` and `GET /api/databases/{id}/backups`.
- Deterministic ordering: newest first by timestamp plus primary key tie-breaker.

### Callers that need full data (must not be silently truncated at 25)

| Caller in `ui/src/` | Endpoint | How it gets full data |
| --- | --- | --- |
| `ServiceWizard.svelte` (project picker) | `GET /api/projects` | Fetch with `?all=true` (or dedicated lightweight loop if `total > projects.length`). |
| `apps/[id]/advanced/+page.svelte` (move app project picker) | `GET /api/projects` | Same `?all=true` option. |
| `apps/[id]/volumes/+page.svelte` (attach volume picker) | `GET /api/volumes` | Fetch with `?all=true`. |
| `routes/+page.svelte` (projects home cards & counts) | `GET /api/projects`, `GET /api/apps` | Home table paginates projects server-side; `GET /api/apps` is not paginated (or keeps all apps for counts). |
| `routes/+layout.svelte` (`Cmd/Ctrl+K` command palette) | `GET /api/projects`, `GET /api/apps`, `GET /api/databases` | Uses `?all=true` on `projects` (apps and databases remain full lists). |
| `routes/activity/+page.svelte` (app filter dropdown) | `GET /api/apps` | `GET /api/apps` stays full (not a paginated table). |
| `routes/deployments/+page.svelte` (global deployments) | `GET /api/deployments` | Switches from looping `getApp()` per app to server-side paginated `GET /api/deployments`. |
| `routes/domains/+page.svelte` (global domains) | `GET /api/domains` | Switches from looping `getDomains()` per app to server-side paginated `GET /api/domains`. |

> Note: `?all=true` is restricted to `GET /api/projects` and `GET /api/volumes` (used by pickers and command search), capped internally at a generous safety limit (e.g. `1000`).

---

## 3. Types (mirrors Go structs in step 5)

### 3.1 Pagination envelope

```ts
export interface PageMeta {
  total: number;
  limit: number; // effective limit returned by server (clamped to <= 100)
  offset: number;
}
```

### 3.2 Global Deployments & Global Domains (new)

`GlobalDeploymentItem` intentionally omits `build_logs`, `startup_logs`, and `rollback_eligible` (use the
single-deployment or app-deployments endpoints for those). `GlobalDomainItem` intentionally omits the live
`dns` check field and uses the stored DNS state plus the local certificate cache (`deploy.DomainStatusOf`).

```ts
export interface GlobalDeploymentItem {
  id: string;
  app_id: string;
  app_name: string;
  project_id: string;
  project_name: string;
  source_type: string;
  branch?: string;
  release_number: number;
  status: string;
  status_label: string;
  trigger: string;
  commit_hash: string;
  commit_message: string;
  error_message?: string;
  started_at: string;
  finished_at?: string;
}

export interface GlobalDeploymentsResponse extends PageMeta {
  deployments: GlobalDeploymentItem[];
}

export interface GlobalDomainItem {
  app_id: string;
  app_name: string;
  project_id: string;
  project_name: string;
  domain: string;
  role: string;
  dns_verified: boolean;
  certificate: CertificateInfo;
  path_prefix?: string;
}

export interface GlobalDomainsResponse extends PageMeta {
  domains: GlobalDomainItem[];
  server_ip: string;
  panel_domain: string;
}
```

### 3.3 Project variables (`PRJ-7`–`PRJ-9`) & App variables

Project variables apply to **apps only** (not databases). Uses existing `runtime` / `build_time` field names.

```ts
export interface AffectedAppInfo {
  id: string;
  name: string;
}

export interface ProjectEnvVarView {
  key: string;
  runtime: boolean;
  build_time: boolean;
  shared_with: string[];  // app names in the project ([] when empty)
  overridden_by: string[]; // app names that define their own value for this key
}

export interface ProjectEnvResponse {
  version: number;
  updated_at: string;     // last change time of the project variable set
  variables: ProjectEnvVarView[];
  affected_apps: AffectedAppInfo[];
}

export interface ProjectEnvVarInput {
  key: string;
  value?: string;       // omitted/empty with keep_value=true keeps encrypted value
  keep_value?: boolean;
  runtime: boolean;
  build_time: boolean;
}

// Single/bulk write endpoint: PUT /api/projects/{id}/env
// Returns 400 if version is missing, 409 Conflict if version does not match current project env version.
export interface UpdateProjectEnvRequest {
  version: number;
  mode: 'replace' | 'merge';
  variables: ProjectEnvVarInput[];
}

export interface UpdateProjectEnvResponse {
  version: number;
  updated_at: string;
  variables: ProjectEnvVarView[];
  affected_apps: AffectedAppInfo[];
}

// App bulk/single write endpoint: PUT /api/apps/{id}/env
// Keeps the existing `env` field name (UpdateAppEnvRequest), NOT `variables`.
// Optimistic lock: when `version` is provided and does not match the current app env version, returns 409 Conflict.
// During transition, a missing `version` skips the optimistic lock check for legacy callers; the new UI MUST always send `version`.
export interface UpdateAppEnvRequestV2 {
  version?: number;
  mode?: 'replace' | 'merge'; // defaults to 'replace' for backwards compatibility
  env: Array<{
    key: string;
    value?: string;
    keep_value?: boolean;
    runtime: boolean;
    build_time: boolean;
    reference?: EnvReferenceInput;
  }>;
}

// Extends existing EnvVarMetadata (keeps key, runtime, build_time, reference).
// Note: the same key can appear in both project and app scope (e.g. TZ), so the UI must key rows by `source + key`, not `key` alone.
export type EnvVarSource = 'app' | 'project' | 'reference' | 'linked_database';

export interface EnvVarMetadataExtended extends EnvVarMetadata {
  source?: EnvVarSource;  // defaults to 'app' (or 'reference' when reference is set)
  source_name?: string;   // project name or linked db/service name
  overridden?: boolean;   // true when shadowed by app's own variable with the same key
}
```

### 3.4 Audited Copy (replaces Reveal)

No Reveal button exists in the new UI. Copy fetches a single secret value over an audited endpoint (`secret_copy`) and writes it to the clipboard without ever rendering it.

```ts
export interface EnvCopyRequest {
  key: string;
  scope: 'runtime' | 'build_time';
}

export interface EnvCopyResponse {
  key: string;
  scope: 'runtime' | 'build_time';
  value: string;
}

export interface DatabaseCopyRequest {
  field: 'password' | 'url';
}

export interface DatabaseCopyResponse {
  field: 'password' | 'url';
  value: string;
}

export interface DatabaseEnvCopyRequest {
  key: string;
}

export interface DatabaseEnvCopyResponse {
  key: string;
  value: string;
}
```

### 3.5 Notifications (`NOTIF-1`–`NOTIF-5`)

Channel-routable events (Email & Webhook switches) are distinct from bell-only events (`dns_problem`, `update_available`).

```ts
export type NotificationChannelEventKey =
  | 'deploy_failed'
  | 'app_crash'
  | 'backup_failed'
  | 'cert_renewal_failing'
  | 'disk_high'
  | 'deploy_succeeded'
  | 'new_device_login';

export type NotificationBellOnlyEventKey = 'dns_problem' | 'update_available';

export type NotificationEventKey =
  | NotificationChannelEventKey
  | NotificationBellOnlyEventKey;

export type NotificationSeverity = 'error' | 'warning' | 'info';

export interface NotificationItem {
  id: string;
  event: NotificationEventKey;
  severity: NotificationSeverity;
  title: string;
  detail: string;
  href?: string;
  app_id?: string;
  project_id?: string;
  read: boolean;
  resolved_at?: string;
  created_at: string;
}

export interface NotificationsFeedResponse extends PageMeta {
  unread_count: number;
  items: NotificationItem[];
}

export interface MarkNotificationsReadRequest {
  ids?: string[]; // empty/omitted marks all unread as read
}

export interface NotificationChannelSwitches {
  email: boolean;
  webhook: boolean;
}

export interface SMTPSettingsView {
  host: string;
  port: number;
  username: string;
  has_password: boolean; // encrypted at rest; never returned
  from: string;
  to: string;
}

export interface SMTPSettingsInput {
  host: string;
  port: number;
  username: string;
  password?: string; // omitted/empty keeps stored password when has_password=true
  clear_password?: boolean;
  from: string;
  to: string;
}

export type WebhookFormat =
  | 'auto'
  | 'slack'
  | 'discord'
  | 'ntfy'
  | 'telegram'
  | 'generic';

export interface NotificationSettingsResponse {
  smtp: SMTPSettingsView;
  has_webhook: boolean;  // full URL is encrypted at rest and never returned
  webhook_host: string;  // host only (e.g. "hooks.slack.com"), never path/query/token
  webhook_format: WebhookFormat;
  events: Record<NotificationChannelEventKey, NotificationChannelSwitches>;
  updated_at?: string;
}

export interface UpdateNotificationSettingsRequest {
  smtp: SMTPSettingsInput;
  webhook_url?: string;  // omitted/empty keeps stored URL when has_webhook=true
  webhook_format?: WebhookFormat;
  clear_webhook?: boolean;
  events: Record<NotificationChannelEventKey, NotificationChannelSwitches>;
}

export interface TestNotificationRequest {
  channel: 'email' | 'webhook' | 'all';
}

export interface TestNotificationResult {
  channel: 'email' | 'webhook';
  ok: boolean;
  error?: string; // never contains webhook URL, tokens, or SMTP password
}

export interface TestNotificationResponse {
  results: TestNotificationResult[];
}
```

### 3.6 `.env.example` import (`APP-15`)

Follows the canvas: returns example values prefilled and editable; the page marks an empty value as
"needs a value" by itself. Existing keys are flagged `already_set: true` (for keys the app owns in any
scope, references included; always `false` for the repo endpoint) and left alone by default. Values
are never logged.

```ts
export interface EnvExampleEntry {
  key: string;
  value: string;            // prefilled from .env.example; "" when empty
  already_set: boolean;
}

export interface EnvExampleLineIssue {
  line: number;
  reason: string;           // fixed reason string; never contains line text or secrets
}

export interface EnvExampleResponse {
  found: boolean;
  path: string;             // file actually read (e.g. "apps/web/.env.example" or ".env.example")
  entries: EnvExampleEntry[];
  skipped: EnvExampleLineIssue[];
  invalid: EnvExampleLineIssue[];
}
```
