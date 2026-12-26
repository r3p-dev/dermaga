# v0.18.0 Draft: PRD Requirements & API Contract

Status: **Draft — waiting for owner approval** (Step 1 of `v0.18.0`, UI rewrite to the canvas).

No application code is changed in this step. After approval, the owner decides whether to fold the PRD
items into `docs/PRD/` and the Go structs into `internal/server/types.go` (generated to TypeScript via
`tygo` in step 5). During steps 2–4 (UI with mock mode), the TypeScript contract mirrors these shapes.

---

## 1. Draft PRD requirements

### 1.1 Project variables (`PRJ-6`–`PRJ-8`)

- **PRJ-6** Each project supports shared environment variables (runtime and optional build-time) that apply
  to every app in the project on its next deploy. On a key collision, the app's own variable wins. In the
  app's **Variables** tab, inherited variables are marked with source `"Project variable"`.
- **PRJ-7** Project variables are encrypted at rest with AES-256-GCM bound to their column, versioned
  (append-only versions table, no table rebuilds), and never returned in plaintext by list/detail endpoints.
  Every release snapshots the effective project variable version alongside the app's own env version so
  rollback restores them.
- **PRJ-8** Creating, editing, deleting, or bulk-saving a project variable returns the list of affected
  services so the panel can ask the owner whether to redeploy them. Per row, the panel offers only Copy
  (fetched via an explicit audited endpoint without rendering the value), Edit (without showing the current
  value), and Delete. No Reveal button exists anywhere.

### 1.2 Notifications (`NOTIF-1`–`NOTIF-6`)

- **NOTIF-1 (In-app bell)** The top bar bell lists recent problems (failed deploys, crash loops / paused
  restarts, certificate or DNS problems, disk above 85%, backup failures) with unread state, mark-read, and
  an **All activity** link to Activity.
- **NOTIF-2 (Channels)** **Settings → Notifications** configures two channels:
  - **Email**: SMTP host, port, optional username, password (stored encrypted at rest, never returned),
    From address, and To address.
  - **Webhook**: HTTPS URL receiving JSON `POST` payloads (works with Slack, Discord, ntfy, and
    webhook-based Telegram bots).
  - Includes **Send test** (per channel or both) and **Save**.
- **NOTIF-3 (Events)** Independent Email and Webhook switches per event:
  - `deploy_failed` — Deploy failed (includes the last 20 log lines, masked per `SEC-9`)
  - `app_crash` — App crashed or restart paused (crash loop)
  - `backup_failed` — Backup failed (scheduled database backups from `v0.17.1`)
  - `cert_renewal_failing` — Certificate renewal failing (14 days before expiry)
  - `disk_high` — Disk above 85%
  - `deploy_succeeded` — Deploy succeeded
  - `new_device_login` — Sign-in from a new device
- **NOTIF-4 (Safety & reliability)** Notification payloads never contain secret values. Repeated identical
  events are deduplicated/rate-limited. SMTP and webhook deliveries run asynchronously with timeouts and
  never block deploys or HTTP requests. Delivery failures are recorded in Activity.
- **NOTIF-5 (Webhook SSRF protection)** Webhook URLs MUST:
  - use `https://` only (reject `http://`, `file://`, etc.);
  - be validated at save time AND at dial time on the **actual resolved IP being connected to** (prevents
    DNS rebinding);
  - block loopback (`127.0.0.0/8`, `::1/128`), private (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`),
    link-local (`169.254.0.0/16`, `fe80::/10`), multicast (`224.0.0.0/4`, `ff00::/8`), unspecified
    (`0.0.0.0/8`, `::/128`), CGNAT (`100.64.0.0/10`), IPv6 ULA (`fc00::/7`), and IPv4-mapped IPv6
    addresses (`::ffff:0:0/96`) resolving to any blocked range;
  - never follow HTTP redirects (`CheckRedirect` returns error);
  - enforce a request timeout (e.g. 10 s) and a response body size limit (e.g. 64 KiB).

### 1.3 Pagination (`UI-9`)

- **UI-9** Every list endpoint rendered as a table accepts `?limit=<n>&offset=<m>` and returns `total`,
  `limit`, and `offset` alongside the items slice, with a deterministic sort order (newest first by
  timestamp + primary key tie-breaker unless specified).
  - Applies to: projects, deployments (global and per app), domains, activity (audit logs), sessions, job
    runs, uploads, volumes, backups.
  - Default `limit`: `25`; maximum `limit`: `100` (clamped or rejected consistently with `400`).
  - `offset` `< 0` rejected with `400`.

### 1.4 `.env.example` import (`APP-14`)

- **APP-14** Through the connected GitHub App (read-only `contents: read`; repo is never written), the
  panel can read `.env.example` from an app's repository at its configured branch.
  - Used by **Add service** and **Import .env.example** on the **Variables** tab.
  - Returns a checklist of parsed keys (with empty values to fill; existing keys clearly flagged so they
    are left alone unless chosen). Missing `.env.example` returns a calm empty state (`found: false`),
    never an error banner.

### 1.5 Bulk paste (`APP-15`)

- **APP-15** On **Add service** and **Variables** (app and project), **Bulk paste** parses `KEY=value`
  lines (supporting `#` comments, blank lines, optional `export ` prefix, and single/double quotes),
  previews new keys, conflicting/replaced keys, skipped comments, and line errors, then saves all valid
  entries in one request.

---

## 2. API contract (request / response types only)

All endpoints require session auth (`requireAuth`) and obey existing `SEC-3` Origin/Host and `SEC-15` body
limit rules. Secret values are never logged or returned except via the explicit audited copy endpoint.

### 2.1 Shared pagination query & envelope

```ts
export interface PageQuery {
  limit?: number;  // default 25, max 100
  offset?: number; // default 0, min 0
}

export interface PageMeta {
  total: number;
  limit: number;
  offset: number;
}
```

Existing list endpoints gain `limit`, `offset`, `total` in their response objects (keeping existing item
field names unchanged so existing callers stay compatible):

- `GET /api/projects` → `{ projects: ProjectSummary[], total, limit, offset }`
- `GET /api/deployments` → `{ deployments: DeploymentInfo[], total, limit, offset }`
- `GET /api/apps/{id}/deployments` → `{ deployments: DeploymentInfo[], total, limit, offset }`
- `GET /api/domains` → `{ domains: DomainView[], total, limit, offset }`
- `GET /api/audit-logs` → `{ entries: AuditLogEntry[], total, limit, offset }` (already has `total`)
- `GET /api/auth/sessions` → `{ sessions: ActiveSessionEntry[], total, limit, offset }`
- `GET /api/jobs/{id}/runs` → `{ runs: JobRunInfo[], total, limit, offset }`
- `GET /api/uploads` → `{ uploads: UploadInfo[], total, limit, offset }`
- `GET /api/volumes` → `{ volumes: VolumeInfo[], total, limit, offset }`
- `GET /api/databases/{id}/backups` → `{ backups: BackupInfo[], total, limit, offset }`

### 2.2 Project variables

Endpoints:
- `GET /api/projects/{id}/env`
- `PUT /api/projects/{id}/env` (single/bulk replace or upsert — see request below)
- `POST /api/projects/{id}/env/copy` (audited single-key value fetch for clipboard copy; never rendered)
- `DELETE /api/projects/{id}/env/{key}`

```ts
export interface ProjectEnvVarView {
  key: string;
  is_build: boolean;
  is_runtime: boolean;
  shared_with: string[]; // affected service names in the project
  updated_at: string;
}

export interface ProjectEnvResponse {
  version: number;
  variables: ProjectEnvVarView[];
  affected_services: AffectedServiceInfo[];
}

export interface AffectedServiceInfo {
  id: string;
  name: string;
  kind: 'app' | 'database';
  has_override: boolean; // true if the service defines its own key with same name
}

export interface ProjectEnvVarInput {
  key: string;
  value?: string;      // omitted or empty on edit with keep_value=true keeps existing encrypted value
  keep_value?: boolean;
  is_runtime: boolean;
  is_build: boolean;
}

export interface UpdateProjectEnvRequest {
  variables: ProjectEnvVarInput[];
  // Optional: when bulk pasting, only listed keys are upserted instead of replacing the whole set.
  mode?: 'replace' | 'merge';
}

export interface UpdateProjectEnvResponse {
  version: number;
  variables: ProjectEnvVarView[];
  affected_services: AffectedServiceInfo[];
}

export interface EnvCopyRequest {
  key: string;
}

export interface EnvCopyResponse {
  key: string;
  value: string; // returned only to be placed in clipboard; recorded in audit_logs as secret_copy
}
```

App variables (`EnvVarMetadata` in `GET /api/apps/{id}`) gain source metadata so the UI can show inherited
variables without extra round trips:

```ts
export type EnvVarSource = 'app' | 'project' | 'reference' | 'linked_database';

export interface EnvVarMetadataV2 {
  key: string;
  is_runtime: boolean;
  is_build: boolean;
  source: EnvVarSource;
  source_name?: string; // e.g. project name or linked db/service name
  overridden?: boolean; // true on project variable when app defines same key
}
```

### 2.3 Notifications

Endpoints:
- `GET /api/notifications` (in-app bell feed)
- `POST /api/notifications/read` (mark one or all read)
- `GET /api/settings/notifications`
- `PUT /api/settings/notifications`
- `POST /api/settings/notifications/test`

```ts
export type NotificationEventKey =
  | 'deploy_failed'
  | 'app_crash'
  | 'backup_failed'
  | 'cert_renewal_failing'
  | 'disk_high'
  | 'deploy_succeeded'
  | 'new_device_login';

export type NotificationSeverity = 'error' | 'warning' | 'info';

export interface NotificationItem {
  id: string;
  event: NotificationEventKey;
  severity: NotificationSeverity;
  title: string;
  detail: string;
  href?: string;      // target route in panel
  app_id?: string;
  project_id?: string;
  read: boolean;
  created_at: string;
}

export interface NotificationsFeedResponse {
  unread_count: number;
  items: NotificationItem[];
  total: number;
  limit: number;
  offset: number;
}

export interface MarkNotificationsReadRequest {
  ids?: string[]; // empty or omitted marks all unread as read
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
  password?: string; // omitted or empty keeps stored password when has_password=true
  clear_password?: boolean;
  from: string;
  to: string;
}

export interface NotificationSettingsResponse {
  smtp: SMTPSettingsView;
  webhook_url: string;
  events: Record<NotificationEventKey, NotificationChannelSwitches>;
  updated_at?: string;
}

export interface UpdateNotificationSettingsRequest {
  smtp: SMTPSettingsInput;
  webhook_url: string; // validated: https only, SSRF-blocked
  events: Record<NotificationEventKey, NotificationChannelSwitches>;
}

export interface TestNotificationRequest {
  channel: 'email' | 'webhook' | 'all';
}

export interface TestNotificationResult {
  channel: 'email' | 'webhook';
  ok: boolean;
  error?: string;
}

export interface TestNotificationResponse {
  results: TestNotificationResult[];
}
```

### 2.4 `.env.example` import

Endpoints:
- `GET /api/github/repos/{owner}/{repo}/env-example?branch=<branch>`
- `GET /api/apps/{id}/env-example` (uses the app's repo and branch)

```ts
export interface EnvExampleEntry {
  key: string;
  already_set: boolean;
  is_reference_hint?: boolean; // e.g. DB_HOST / DATABASE_URL
}

export interface EnvExampleResponse {
  found: boolean;
  path: string;     // ".env.example"
  branch: string;
  entries: EnvExampleEntry[]; // values intentionally omitted/empty per owner rule
}
```

### 2.5 Bulk paste

The browser parses `KEY=value` lines (comments `#`, quotes `'...'` / `"..."`, `export `) and shows a
preview with new / conflicting / skipped counts. Saving uses the single-request upsert endpoints:

- Apps: `POST /api/apps/{id}/env/bulk`
- Projects: `POST /api/projects/{id}/env/bulk`

```ts
export interface BulkEnvRequest {
  variables: Array<{
    key: string;
    value: string;
  }>;
  is_runtime: boolean;
  is_build: boolean;
  overwrite_existing: boolean;
}

export interface BulkEnvResponse {
  added: number;
  updated: number;
  skipped: number;
  version: number;
  affected_services?: AffectedServiceInfo[]; // populated for project scope
}
```

---

## 3. Open decisions to confirm before Step 5 (backend)

1. For `GET /api/apps/{id}/env-example`: should values from `.env.example` be omitted completely (empty
   strings in the checklist, matching the owner rule in the prompt) instead of showing example placeholder
   values as shown on the `Service-Variables.dc.html` canvas board?
2. Should `POST /api/apps/{id}/env/copy` and `POST /api/projects/{id}/env/copy` replace the old reveal
   endpoints for the UI, while keeping the backend audit event clearly labelled (`secret_copy`)?
3. On pagination, should out-of-range `limit > 100` be clamped to `100` or rejected with `400 Bad Request`?
