# Evidence: M9 (0.9.0) — Server care: app status, disk, dashboard, doctor

Commit under review: `b6cf24b` (`v0.9.0-rc.3`, plus docs for `v0.9.0`). Checkpoint: whole milestone (M9a `v0.9.0-rc.1` + M9b `v0.9.0-rc.2` / `v0.9.0-rc.3`).

## Acceptance criteria

| Criterion (req ID) | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| `RUN-1`–`RUN-3`, `DASH-2`: live status, crash loop + logs, recovery, Restart | PASS | `tmp/evidence/M9/logs/vm-runtime-and-crashloop.log`, `tmp/evidence/M9/logs/vm-restart.log` | see below |
| `APP-8`: `push_ignored` 15m Activity throttle + Last ignored push count | PASS | `tmp/evidence/M9/logs/vm-push-ignored-throttle.log` | see below |
| `DASH-1`, `DISK-1`–`DISK-3`: System page, cleanup preserves live/rollback, >95% refuses builds (507) | PASS | `tmp/evidence/M9/logs/vm-system-rc3.log`, `tmp/evidence/M9/logs/vm-disk-full-rc3.log` | see below |
| `DOC-1`, `DOC-2`, `DASH-3`: provoked doctor failures on Health & Dashboard, restored | PASS | `tmp/evidence/M9/logs/vm-doctor-provoke.log` | see below |
| `NFR-2`: daemon idle RSS < 30 MB, Traefik + daemon < 100 MB | PASS | `tmp/evidence/M9/logs/vm-nfr2.log` | see below |
| `REL-10`: `SETUP.md` §3.2 reboot (`sudo reboot`) brings services & app back | PASS | `tmp/evidence/M9/logs/vm-reboot-rc3.log` | see below |
| Upgrade `0.8.0 → rc.1 → rc.2 → rc.3` under `oha` 50 req/s (no Traefik restart) | PASS | `tmp/evidence/M9/logs/vm-upgrade-rc3.log` | see below |
| Demo state, invariants, denied-login check (last) | PASS | `tmp/evidence/M9/logs/vm-seed-rc3.log`, `tmp/evidence/M9/logs/vm-denied-logins-rc3.log` | see below |

### `RUN-1`, `RUN-2`, `DASH-2`: `vm-runtime-and-crashloop.log`

```text
API runtime: {"state":"running","uptime_sec":34003,"restart_count":0,"cpu_percent":"0.12%","memory_usage":"208.9kB / 536.9MB","memory_percent":"0.04%"}
podman stats: {"name":"app-testapp-r2","cpu_percent":"0.12%","mem_usage":"208.9kB / 536.9MB","mem_percent":"0.04%"}
After 1 crash-restart: {"state":"running","uptime_sec":3,"restart_count":1,"cpu_percent":"0.12%","memory_usage":"208.9kB / 536.9MB","memory_percent":"0.04%"}
Crash loop state: {"state":"crash_loop","restart_count":3,"log_tail_count":15,"first_log":"Dec 01 22:43:42 dermaga-vm podman[333383]: ..."}
Recovered runtime: {"state":"running","uptime_sec":8,"restart_count":0,"cpu_percent":"0.23%","memory_usage":"204.8kB / 536.9MB","memory_percent":"0.04%"}
```

### `RUN-3`: `vm-restart.log`

```text
=== POST /api/apps/app_2a8e9341ef3a6b5c292c1086/restart at 05:44:32
{"status":"restarted"}
HTTP 200
status codes: {"200":964,"429":35,"502":2}
errors: {}
Post-restart HTTP code: 200
Activity entry: {"event":"restart","origin":"panel","actor":"admin","description":"Restarted live release r3 of testapp.","created_at":"2026-12-01T22:44:33Z"}
```

### `APP-8`: `vm-push-ignored-throttle.log`

```text
2026-12-02T08:09:00+07:00 event=push delivery=f483bfae-edec-11f1-9a7e-40163fb18b06 bytes=7762 sha256=ae566e322de3 status=202
2026-12-02T08:09:04+07:00 event=push delivery=f68660cc-edec-11f1-87f6-2b200c1f34cd bytes=7779 sha256=2f979d234ccc status=202
2026-12-02T08:09:08+07:00 event=push delivery=f940ce42-edec-11f1-824a-84cd97d743de bytes=7779 sha256=b19e5c7270ed status=202
Activity push_ignored count for test-throttle: 1
last_ignored_push: {"description":"Push to test-throttle (aeecc44) ignored for testapp: the app deploys from main.","created_at":"2026-12-02T01:09:08Z","count":3}
```

### `DASH-1`, `DISK-3`: `vm-system-rc3.log` & `vm-disk-full-rc3.log`

```text
API podman category: {"key":"podman","label":"Podman images, containers, and build cache","size_bytes":210063303,"reclaimable_bytes":225248}
Host podman system df: size=210063303 reclaimable=225248
Deploy response while full: {"error":"disk usage at or above 95% (98%): new builds are refused while running apps keep serving; free space on the System page"}
HTTP 507
testapp HTTP code while full: 200
Dashboard disk warning: [{"category":"disk","severity":"fail","message":"Disk usage is 98% used. New builds are refused above 95%. Free space: podman system df","href":"/system"}]
Dashboard disk warnings after cleanup: []
```

### `DOC-1`, `DOC-3`: `vm-doctor-provoke.log`

```text
Health (traefik stopped): {"name":"traefik","status":"fail","detail":"traefik.service is inactive","fix":"Run: journalctl --user -u traefik.service -n 50"}
Dashboard warning: {"category":"doctor","severity":"fail","message":"traefik: traefik.service is inactive","href":"/settings?tab=health"}
testapp HTTP code: 200
Health (bad DNS): {"name":"domains dns","status":"fail","detail":"DNS does not point to 192.168.122.217: good.dermaga.test, wrong.dermaga.test",...}
```

### `NFR-2` & `REL-10`: `vm-nfr2.log` & `vm-reboot-rc3.log`

```text
dermaga idle RSS: 18.68 MB (19128 kB) [budget < 30 MB]
traefik cgroup/RSS: 23.55 MB (24120 kB)
traefik + dermaga: 42.23 MB (43248 kB) [budget < 100 MB]

=== Rebooting dermaga-vm strictly via SETUP §3.2 (sudo -S reboot over SSH)
Boot time before: 2026-12-02 01:11:55
Boot time after: 2026-12-02 01:12:28
dermaga version v0.9.0-rc.3 (commit b6cf24b)
testapp HTTP code after reboot: 200
```

## Run & view

- Open tunnel: `ssh -N -L 7070:127.0.0.1:7070 dermaga-vm`, visit `http://127.0.0.1:7070`.
- Demo state (`test/vm/seed.sh`): `testapp` live on `r3`, rollback images `r2`/`r1` retained, Pebble + test DNS active.
- Click **System** in the sidebar to view host CPU, available RAM, swap, updates, 5-category disk breakdown, and **Clean up**; click **Settings → Health** for full `doctor` checks; click **Apps → testapp → Restart** for live release restart.

## Screens

Verified in `make test-browser` (18/18 Playwright + axe-core WCAG 2.1 AA across 1280×800 and 375×667, light & dark):
- `ui/e2e/system.test.ts`: `/system` (Versions & Host, CPU/Memory/Updates, 5-category Disk Usage, Clean up banner) and `/settings?tab=health` (Host Health Checks, Run checks button).
- `ui/e2e/panel.test.ts`: Dashboard, Apps, Activity, Settings, Logout (timeout raised to `90_000` ms).

## How it works

```mermaid
sequenceDiagram
  participant UI
  participant API as internal/server
  participant D as deploy.Engine / doctor
  participant H as host (systemd / podman / df)
  UI->>API: GET /api/system | POST /api/system/cleanup | POST /api/apps/{id}/restart | GET /api/settings/health
  API->>D: DiskBreakdown / RunCleanup / RestartApp / doctor.Checker.Run
  D->>H: df -B1 / podman system df / systemctl --user / journalctl
  H-->>D: live metrics / unit state / log tail
  D-->>API: typed result
  API-->>UI: JSON response
```

## Code tour

1. `internal/deploy/runtime.go`: `AppRuntimeStatus`, 5-minute windowed crash-loop detection, 5s `podman stats` cache, `RestartApp`.
2. `internal/deploy/push.go`: 15-minute `push_ignored` Activity throttle + persistent `last_ignored_push` count.
3. `internal/deploy/disk.go` & `internal/store/apps.go`: `DISK-1`–`DISK-3` cleanup, build log pruning (>20), 5-category `DiskBreakdown` (Podman 5 array & object JSON), `ErrDiskFull` (>=95%).
4. `internal/doctor/doctor.go`: `RunLocal` vs `Run`, Traefik file-provider error check, all-domains DNS check, live GitHub App check.
5. `internal/server/system.go` & `internal/server/apps.go`: `/api/system`, `/api/system/cleanup`, `/api/settings/health`, `/api/apps/{id}/restart`, `DASH-3` warnings, `507` on `ErrDiskFull`.
6. `ui/src/routes/system/+page.svelte`, `ui/src/lib/components/HealthSettings.svelte`, `ui/src/routes/+page.svelte`, `ui/src/lib/components/AppsList.svelte`, `ui/src/routes/apps/[id]/+page.svelte`: System page, Health tab, Dashboard warnings & runtime cards, App Detail Runtime & Restart modal.

## Decisions & deviations

- `push_ignored` throttled per `(app_id, ref, reason)` for 15 minutes in `audit_logs`, always updating `settings.last_ignored_push` with `count`.
- Crash-loop detection uses restarts within a 5-minute window ($\ge 3$), `Result=start-limit-hit`, or repeating `SubState=auto-restart` instead of cumulative `NRestarts`.
- `doctor.Checker.RunLocal` powers Dashboard `DASH-3` without network calls; `Run` powers `Settings → Health` and `dermaga doctor` and caches network results for Dashboard.
- During `rc.2`, `vm-reboot.sh` mistakenly used `virsh reboot`; replaced in `rc.3` with `SETUP.md` §3.2 (`sudo -S reboot` over SSH).

## Suggested commits

See `tmp/evidence/M9/v090-commits.plan`.
