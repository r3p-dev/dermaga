# Evidence: M15 (0.14.0) — Image source and volumes

Commit under review: `e9c9d83` (plus follow-up `e2e/push.test.ts` + `e2e/domains.test.ts` flake fix and M15 docs).

## Acceptance criteria

| Criterion (req ID) | Status | Log file | Excerpt (≤20 lines) |
| --- | --- | --- | --- |
| `:U` mount overhead on `dermaga-vm` (Podman 5.4.2, 1 GB + 2,000 files) | PASS | `tmp/evidence/M15/logs/m15a-u-measure.log` | `first start :U = 272 ms`, `restart :U = 317 ms`, `uid change :U = 276 ms`, `without :U = 231 ms` |
| `IMG-*` / `VOL-*` migration `0009` row-count proof on `dermaga-vm` DB copy | PASS | `tmp/evidence/M15/logs/m15a-vm-db-migration.log` | `BEFORE version: 8`, `AFTER version: 9`, all table counts unchanged, `PRAGMA foreign_key_check: []` |
| Red-first dry-run `.volume` regression (`TestRecreate_DryRunDirContainsReferencedVolumesOnly`) | PASS | `tmp/evidence/M15/logs/m15b-red-first-dryrun.log` | Red run without `ValidateUnitWithDeps`: `vol=false` (`FAIL`, exit 1); restored: `PASS (0.06s)` |
| Real `podman-system-generator` dry-run (`TestDryRunValidatorWithDeps_RealGenerator`) | PASS | `internal/quadlet/dryrun_test.go` | Host: `PASS (0.01s)`; CI container: `SKIP` (`/usr/lib/systemd/system-generators/podman-system-generator` absent in CI image) |
| VM proof 6a: image app + volume, file persistence, `oha` recreate downtime | PASS | `tmp/evidence/M15/logs/m15b-vm-recreate-oha.log` | `file_after_recreate: m15-persisted-ok`, `rps=13.32 2xx=386 non2xx=5 conn_errors=0 slowest_sec=10.004 measured_downtime_sec=0.38` |
| VM proof 6b: real self-heal on failed health check (`port=9999`) | PASS | `tmp/evidence/M15/logs/m15b-vm-self-heal.log` | `r4_status: failed`, `serving_after_self_heal: m15-persisted-ok`, `recent_activity` recorded |
| VM proof 6c: `testapp` blue-green redeploy under `oha` | PASS | `tmp/evidence/M15/logs/m15b-vm-testapp-bluegreen.log` | `2xx=1751 non2xx=0 errors=0`, `traefik_invocation_before == after (2e925a183cdf46959e51ba48af7154ae)` |
| VM proof 6d: delete app with `delete_volumes=false` keeps volume & file | PASS | `tmp/evidence/M15/logs/m15b-vm-delete-keep-volume.log` | `volume_after_app_delete: m15-caddy-data app_id= None`, `disk_file_after_app_delete: m15-persisted-ok` |
| Playwright Chromium suite in `mcr.microsoft.com/playwright:v1.65.2-noble` | PASS | `tmp/evidence/M15/logs/m15b-ci-playwright-container.log` | `28 passed` (`images-volumes.test.ts` + axe light/dark + keyboard; `push.test.ts` & `domains.test.ts` flake-fixed) |
| `make check` in CI container (`localhost/dermaga-ci:latest`) | PASS | `tmp/evidence/M15/logs/m15b-ci-make-check.log` | `ok ui/lint/test/vulncheck/build-all/policy/shellcheck`, Exit: 0 |
| `make release RELEASE_TAG=v0.14.0` in CI container (throwaway clone) | PASS | `tmp/evidence/M15/logs/m15b-ci-release.log` | `dermaga version v0.14.0`, `checksums.txt`, `release-notes.md`, Exit: 0 |

### m15a-u-measure.log

```text
=== 1. first start with :U (uid 1000) ===
1000:1000
elapsed_ms=272
=== 2. restart/second start with :U (same uid 1000) ===
1000:1000
elapsed_ms=317
=== 3. UID change with :U (uid 2000) ===
2000:2000
elapsed_ms=276
=== 4. start without :U (uid 2000) ===
elapsed_ms=231
cleanup=ok
```

### m15a-vm-db-migration.log

```text
BEFORE version: 8
BEFORE counts: {'apps': 1, 'audit_logs': 74, 'deployments': 2, 'domains': 1, 'env_versions': 1, 'environments': 1, 'github_installations': 1, 'github_repositories': 1, 'projects': 1, 'sessions': 8, 'settings': 20, 'webhook_deliveries': 1}
store.Open migrated OK
AFTER version: 9
AFTER counts: {'app_volumes': 0, 'apps': 1, 'audit_logs': 74, 'deployments': 2, 'domains': 1, 'env_versions': 1, 'environments': 1, 'github_installations': 1, 'github_repositories': 1, 'projects': 1, 'sessions': 8, 'settings': 20, 'volumes': 0, 'webhook_deliveries': 1}
PRAGMA foreign_key_check: []
```

### m15b-red-first-dryrun.log

```text
=== RUN   TestRecreate_DryRunDirContainsReferencedVolumesOnly
    recreate_test.go:189: unexpected dryDirFiles=[app-osrm-r2.container] (container=true vol=false unrelated=false)
--- FAIL: TestRecreate_DryRunDirContainsReferencedVolumesOnly (0.07s)
FAIL
```

### m15b-vm-recreate-oha.log

```text
traefik_invocation_before: 2e925a183cdf46959e51ba48af7154ae
created_volume: vol_4aec3e1cef7a5b863033723b m15-caddy-data
created_app: app_869d4c7af374516af76887e4 dep1: dep_d259992c889dd03feec758b6
attached_volume: m15-caddy-data /usr/share/nginx/html
file_before_recreate: m15-persisted-ok
file_after_recreate: m15-persisted-ok
oha_recreate: rps=13.32 2xx=386 non2xx=5 conn_errors=0 slowest_sec=10.004 p99=9.854531894 codes={'200': 386, '502': 1, '504': 4} errdist={} measured_downtime_sec=0.38
traefik_invocation_after_6a: 2e925a183cdf46959e51ba48af7154ae
```

### m15b-vm-self-heal.log

```text
r4_status: failed error: HTTP health check /hello.txt timed out after 10s
serving_after_self_heal: m15-persisted-ok
recent_activity: [('deploy', 'Triggered manual deploy r4 for app m15-caddy'), ('app_settings_update', 'Updated settings for app m15-caddy'), ('deploy', 'Triggered manual deploy r3 for app m15-caddy')]
```

### m15b-vm-testapp-bluegreen.log

```text
oha_testapp_bluegreen: 2xx=1751 non2xx=0 errors=0 codes={'200': 1751}
traefik_invocation_before: 2e925a183cdf46959e51ba48af7154ae after: 2e925a183cdf46959e51ba48af7154ae
```

### m15b-vm-delete-keep-volume.log

```text
volume_after_app_delete: m15-caddy-data app_id= None
disk_file_after_app_delete: m15-persisted-ok
cleanup_volume_ok
```

## Notes & Decisions

- **UI test diff vs `v0.13.0` (`git diff --stat v0.13.0 -- ui/e2e/`):** added `ui/e2e/images-volumes.test.ts` (+307 lines, 0 deletions); fixed request-synchronization race in `ui/e2e/push.test.ts` (waiting for `PATCH /api/apps/app_push` before checking `saved.at(-1)`) and `ui/e2e/domains.test.ts` (waiting for confirmation text before checking `puts.at(-1)`), keeping all assertions intact.
- **Measured recreate downtime (`RECREATE_DOWNTIME_ESTIMATE`):** `oha` measured `0.30 s` (`7862689`) and `0.38 s` (`e9c9d83`, `5` non-2xx at `13.32 req/s`, `0` connection errors, `slowest_sec=10.004` during drain/backend timeout). `RECREATE_DOWNTIME_ESTIMATE` is set conservatively to `~1–5 s` to cover heavier containers and health-check intervals; M16 database services will be measured separately due to slower shutdown/startup.
- **VM proof findings fixed before release:** (1) `podman-system-generator --dryrun` requires `vol-*.volume` files in `QUADLET_UNIT_DIRS`; (2) `PATCH /api/apps/{id}` skipped `branch` validation for image apps; (3) `cleanupCandidate` and `applyRetention` now check `isImageInUse` (fail-safe + image ID match) and use `podman rmi --ignore` (never `-f`) so self-heal never kills a restarted release sharing the same image.

## Run & view

- Panel URL on `dermaga-vm`: `https://panel.dermaga.test` (or `http://127.0.0.1:7070` via SSH tunnel).
- Create an image app via **New app → Public container image**, attach/detach/delete volumes on `/apps/[id]/volumes`, and check for new digests on `/apps/[id]/advanced`.
