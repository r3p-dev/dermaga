# Evidence: M14 (0.13.0) — Projects (one hidden environment)

Commit under review: `acb8cf4` (clean `origin/main` HEAD; `dermaga version v0.12.0-9-gacb8cf4`). Checkpoints: M14a (`fd039c3..34acc73`) and M14b (`ad4d026..acb8cf4`).

## Acceptance criteria

| Criterion (req ID) | Status | Log file | Excerpt (≤20 lines) |
| --- | --- | --- | --- |
| Task A (`fix(doctor)`): 5 s timeout, bounded `journalctl`/`podman`, deduplicated `RunLocal` | PASS | `internal/doctor/doctor_test.go` | `ok dermaga/internal/doctor` (local + CI container `-race`) |
| `PRJ-1`–`PRJ-5` migration `0008` row-count proof on `dermaga-vm` DB copy | PASS | `tmp/evidence/M14/logs/m14a-vm-db-migration.log` | `Counts equal: True`, `PRAGMA foreign_key_check: []`, `Apps: [(..., 'testapp', 'env_default')]` |
| `PRJ-1`–`PRJ-6` Playwright Chromium suite (`CI=1`, `27 passed`) + `projects.test.ts --repeat-each=10` (`20 passed`) | PASS | `tmp/evidence/M14/logs/m14b-test-browser-chromium.log` | `27 passed`, Exit: 0 |
| Playwright CI container (`mcr.microsoft.com/playwright:v1.65.2-noble`, `--userns=keep-id`) | PASS | `tmp/evidence/M14/logs/m14b-ci-playwright-container.log` | `27 passed`, Exit: 0 |
| `dermaga-vm` clean upgrade from `acb8cf4` (`v0.12.0-9-gacb8cf4`), already-migrated schema 8 start, move `testapp` under `oha`, zero host change | PASS | `tmp/evidence/M14/logs/m14b-vm-upgrade-and-move.log` | `oha status codes: {'200': 401} errors: {}`, `Traefik` & `app-testapp-r2` unchanged, `golden diff lines: 0` |
| `make release RELEASE_TAG=v0.13.0` in CI container (`localhost/dermaga-ci:latest`, clean clone) | PASS | `tmp/evidence/M14/logs/m14b-ci-release.log` | `dermaga version v0.13.0 (commit acb8cf4)`, `checksums.txt`, `release-notes.md`, Exit: 0 |
| `make check` after final M14b edits | PASS | `tmp/evidence/M14/logs/m14b-make-check.log` | `ok ui/lint/test/vulncheck/build-all/policy/shellcheck`, Exit: 0 |

### m14a-vm-db-migration.log

```text
BEFORE version: 7
BEFORE counts: {'apps': 1, 'deployments': 2, 'env_versions': 1, 'domains': 1, 'audit_logs': 63, 'settings': 20, 'sessions': 7, 'github_installations': 1, 'github_repositories': 1, 'webhook_deliveries': 1}
AFTER version: 8
AFTER counts: {'apps': 1, 'deployments': 2, 'env_versions': 1, 'domains': 1, 'audit_logs': 63, 'settings': 20, 'sessions': 7, 'github_installations': 1, 'github_repositories': 1, 'webhook_deliveries': 1}
Counts equal: True
PRAGMA foreign_key_check: []
Projects: [('prj_default', 'Default')]
Apps: [('app_5584ad3a0ca3a12d835413b0', 'testapp', 'env_default')]
# Exit: 0
```

### m14b-vm-upgrade-and-move.log

```text
dermaga version v0.12.0-9-gacb8cf4 (commit acb8cf4)
{"version":"v0.12.0-9-gacb8cf4"}
-rw------- 1 server server 116K Dec 16 01:27 /home/server/.local/share/dermaga/dermaga.db.before-v0.12.0-6-g34acc73-dirty
schema: 8
projects: [('prj_default', 'Default')]
apps: [('app_5584ad3a0ca3a12d835413b0', 'testapp', 'env_default')]
traefik before: 0 9a04997273e94e36a5d843b993c919e3
app-testapp-r2 before: 0 Tue 2026-12-15 09:57:52 UTC
created project: prj_8070622ca78a77ed
{"project_id":"prj_8070622ca78a77ed","project_name":"Umimaclean","status":"ok"}
{"project_id":"prj_default","project_name":"Default","status":"ok"}
{"status":"ok"}
oha status codes: {'200': 401} errors: {}
traefik after: 0 9a04997273e94e36a5d843b993c919e3
app-testapp-r2 after: 0 Tue 2026-12-15 09:57:52 UTC
golden diff lines: 0
# Exit: 0
```

## M14b screenshots (`tmp/evidence/M14/screenshots/`)

- `projects-list-light-1280.png`: `/` Projects list (1280×800, light): shows `Default` project (`0 services`, `Empty`) with `New project` and `New app` actions and server summary cards.
- `project-empty-light-1280.png`: `/projects/[id]` (1280×800, light): shows renamed project header with `Rename`, `Delete`, `New app` buttons and empty-state prompt.
- `project-empty-dark-375.png`: `/projects/[id]` (375×812, dark): shows mobile-responsive project header, breadcrumbs, and empty-state card with zero horizontal overflow.
- `project-with-app-light-1280.png`: `/projects/[id]` (1280×800, light): shows `umima-web` service card (`Running`, `umima.example.com`) and disabled `Delete` button while project is non-empty.

## Run & view

```bash
make check
cd ui && EVIDENCE_MILESTONE=M14 CI=1 bun x playwright test --project=chromium
cd ui && CI=1 bun x playwright test e2e/projects.test.ts --project=chromium --repeat-each=10
```
