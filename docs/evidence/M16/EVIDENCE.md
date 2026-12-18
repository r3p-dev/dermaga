# Evidence: M16 (0.15.0) — Databases: PostgreSQL

M16a (backend): accepted by the owner 2026-12-17, commits `74d5b08..46fea8c`. M16b: first VM run on a clean build of
`46fea8c`; UI and fixes from the working tree on `46fea8c` (dirty: the suggested commits). M16b starts at "M16b" below.

## M16a: acceptance criteria

Every engine, reconciler and API check runs against the fake host and an in-memory registry. No real PostgreSQL
container has run yet; that is M16b on `dermaga-vm`.

| Criterion (req ID) | Status | Log file | Excerpt (≤20 lines) |
| --- | --- | --- | --- |
| Migration `0010` on a copy of the `dermaga-vm` database | PASS | `tmp/evidence/M16/logs/m16a-vm-db-migration.log` | see below |
| `DB-1` pinned digests exist and have amd64 and arm64 builds | PASS | `tmp/evidence/M16/logs/m16a-pin-archs.log` | see below |
| `DB-2`/`DB-8` image refused: no build for this architecture, no `PG_MAJOR`, `PGDATA` outside the volume, another major | PASS | `tmp/evidence/M16/logs/m16a-db-tests.log` | `TestInspectPostgresImage_DB2_DB8`, `TestDatabasesAPI_ImageRules_DB2_DB8` |
| `DB-3` units accepted by the real Quadlet generator (laptop) | PASS | `tmp/evidence/M16/logs/m16a-real-generator.log` | `--- PASS: TestDryRunValidatorWithDeps_RealGenerator`; skipped in the CI image, which has no generator |
| `DB-3`/`DB-4` password in no argument, file, unit, list or audit entry; URL round-trips without escaping | PASS | `tmp/evidence/M16/logs/m16a-db-tests.log` | `TestDatabaseCreate_DB3_DB4`, `TestDatabaseURLRoundTrip_DB3`, `TestDatabasesAPI_CreateRevealDelete_DB3_DB4_DB9` |
| `DB-4` secret removed on delete, restored by the reconciler from the encrypted credentials | PASS | `tmp/evidence/M16/logs/m16a-db-tests.log` | `TestDatabaseDelete_DB9`, `TestReconcile_Databases_DB9` |
| `DB-6` link variables, the user's own win, rollback keeps the release's, preview names them | PASS | `tmp/evidence/M16/logs/m16a-db-tests.log` | `TestDatabaseLinkEnv_DB6`, `TestDatabasesAPI_Links_DB6_DEP4` |
| `DB-7` dump: foreign origin refused, one at a time, outlives the panel's timeouts, broken one is a failed download, audit start and outcome | PASS | `tmp/evidence/M16/logs/m16a-db-tests.log` | `TestDatabaseDump_DB7`, `TestDatabaseStopStart_DB9`, `TestDatabasesAPI_Dump_DB7` |
| `DB-8` new digest, self-heal to the old one, crash midway | PASS | `tmp/evidence/M16/logs/m16a-db-tests.log` | `TestDatabaseImageRefresh_DB8`, `TestReconcile_DatabaseBackOnRecordedDigest_DB8` |
| Red first: own `.volume` units reported as foreign (since M15) | PASS | `tmp/evidence/M16/logs/m16a-red-volume-foreign.log` | see below |
| Red first: live log showed the value a release was started with after it changed (`SEC-9`) | PASS | `tmp/evidence/M16/logs/m16a-red-app-logs.log` | see below |
| Red first: log tail of a crash loop not masked (`SEC-9`) | PASS | `tmp/evidence/M16/logs/m16a-red-crash-tail.log` | see below |
| Red first: a pinned digest refused once its tag moved (`IMG-2`) | PASS | `tmp/evidence/M16/logs/m16a-red-moved-tag.log` | see below |
| All Go tests with the race detector | PASS | `tmp/evidence/M16/logs/m16a-go-tests-race.log` | `# Exit: 0` |
| `make check` in the CI container | PASS | `tmp/evidence/M16/logs/m16a-ci-make-check.log` | `# Exit: 0` |
| A real database: start without capabilities, secret readable, `podman inspect` without the password, dump and restore, aborted dump, reboot | see M16b | — | below |

### m16a-vm-db-migration.log

```text
BEFORE version: 9 counts: map[app_volumes:0 apps:1 audit_logs:525 deployments:3 domains:1 env_versions:1 environments:1 github_installations:1 github_repositories:1 projects:1 schema_migrations:9 sessions:412 settings:20 volumes:0 webhook_deliveries:1]
AFTER version: 10 counts: map[app_database_links:0 app_volumes:0 apps:1 audit_logs:525 databases:0 deployments:3 domains:1 env_versions:1 environments:1 github_installations:1 github_repositories:1 projects:1 schema_migrations:10 sessions:412 settings:20 volumes:0 webhook_deliveries:1]
foreign_key_check violations: 0
```

### m16a-pin-archs.log

```text
19 sha256:ffa9a6909478743bc0d0ad74a0540bba05b2986730665aa4ad8b092ec0422553 match=yes archs=386,amd64,arm,arm64,ppc64le,riscv64,s390x
18 sha256:768da55bc59463b98ff61568830df30af8bd092a37cd58b96de65ce3ceb8b2a1 match=yes archs=386,amd64,arm,arm64,ppc64le,riscv64,s390x
17 sha256:2c8b5bd9fc09bfde001dd6a6f7cd19294a20be098d555b64c945a1de8a233a49 match=yes archs=386,amd64,arm,arm64,ppc64le,riscv64,s390x
16 sha256:a58e0deb74f7f4e9241cabc21dc18b9ba9d1e6d311fe099edbfd52fc8692c811 match=yes archs=386,amd64,arm,arm64,ppc64le,riscv64,s390x
```

### Red runs, before each fix

```text
    databases_test.go:30: foreign files = [vol-other.volume vol-uploads.volume], want only vol-other.volume
    logs_test.go:80: log not masked:
        data: "key=started-with-this next=[MASKED]"
    database_test.go:525: app: log tail missing or not masked
    registry_test.go:362: got {ImageRef: Digest: PinnedRef: SuggestedPort:0}, resolved digest sha256:0b7c6bd2… does not match requested digest sha256:5ec4b9b1…
```

The crash-tail run is the new code with the masking taken out for one run; the other three ran on the code before the fix.

## Run & view

Nothing new to click until M16b. The tests: `go test -run 'Database|Postgres' ./internal/...`.

## Screens

None: no page changed.

## How it works

`docs/ARCHITECTURE.md` §5.11 (flow and diagram) and §6.2a (states).

## Code tour

1. `internal/store/migrations/0010_m16_databases.sql`, `internal/store/databases.go`: tables, name rule, links.
2. `internal/quadlet/database.go` and `testdata/database-*.golden`: the unit, without a password.
3. `internal/deploy/registry.go`: `InspectPostgresImage`, the checks before anything is stored.
4. `internal/deploy/database.go`: credentials, lifecycle, image update, links, dump.
5. `internal/host/host.go`: `StreamOutput`, raw output to the browser.
6. `internal/reconciler/databases.go`: startup repair.
7. `internal/server/databases.go`: the routes.

## Decisions & deviations

- DEC-56 (8)–(10): image checks, digest before tag, one lock per database, secret lifecycle.
- A reference with tag and digest is now resolved by its digest, for image apps too. Before, dermaga refused it once the tag moved.
- A dump holds the database's lock: stop, update, delete and link answer 409 until it ends (at most 15 minutes).
- `NewRegistryClientWithTransport` exists only so that tests of other packages reach no real registry.

## Known limitations / deferred

- Everything that needs a real container: M16b, first item in `docs/PLAN.md`'s handoff.
- A project's `running_count` now includes databases; its page still divides by `app_count` until M16b's UI. No database can be created from the panel before that.

## Suggested commits

M16a: pushed. M16b: `tmp/evidence/M16/m16b.plan`.

# M16b: UI and `dermaga-vm`

## M16b: acceptance criteria

| Criterion (req ID) | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| `DB-3` `User=postgres` without capabilities writes a fresh volume, reads the secret; password not in inspect, units, env files, journal or arguments; no published port | PASS | `tmp/evidence/M16/logs/m16b-risk-create.log` | see below |
| `DB-8` a stopped database's image survives `podman image prune -f` and the panel's cleanup | PASS | `tmp/evidence/M16/logs/m16b-risk-prune.log` | see below |
| `DB-7` aborted dump: `pg_dump` ends, lock released, audited; stop, restart, delete and a second dump answer 409 meanwhile | PASS | `tmp/evidence/M16/logs/m16b-risk-dump.log` | see below |
| `DB-2` PostGIS as a custom image, spatial query | PASS | `tmp/evidence/M16/logs/m16b-proof-gis.log` | `postgis 3.6.4`, `Bundaran HI\|2217` |
| `DB-7` dump into a new PostgreSQL database: `pg_restore` exit 0, same data | PASS | `tmp/evidence/M16/logs/m16b-proof-plainrestore.log` | `table big is the same 150000\|03f56eb359e7cf441b2d3f40020c6412` |
| `DB-7` the same for PostGIS: same data; only the messages for `tiger` and `topology` | PASS | `tmp/evidence/M16/logs/m16b-proof-restore.log` | `restored data is the same 3\|d6da5d67…` |
| `DB-6` a linked app writes and reads over HTTPS; second link and delete refused | PASS | `tmp/evidence/M16/logs/m16b-proof-link.log` | `written through the app` |
| `DB-9` data survives a restart and an app redeploy | PASS | `tmp/evidence/M16/logs/m16b-proof-churn.log` | `ok   read through the app` (twice) |
| `DB-8` new digest 18.0 → 18.7, data kept, interruption measured | PASS | `tmp/evidence/M16/logs/m16b-proof-refresh.log` | see below |
| `VOL-7` recreate timeline of an image app with a volume | PASS | `tmp/evidence/M16/logs/m16b-proof-timeline.log`, `tmp/evidence/M16/logs/m16b-proof-timeline-2.log` | see below |
| `DEP-1` `testapp` blue-green at 50 req/s | PASS | `tmp/evidence/M16/logs/m16b-proof-bluegreen.log` | `{"codes":{"200":6001},"errors":{}}` |
| Traefik not restarted by dermaga | PASS | `tmp/evidence/M16/logs/m16b-traefik-baseline.log`, `tmp/evidence/M16/logs/m16b-proof-bluegreen.log` | see below |
| Image app rolls back to a release whose image was removed (`DEP-4`, `IMG-2`) | PASS | `tmp/evidence/M16/logs/m16b-risk-rollback-repull.log` | pulled again, active |
| Red first: a layer digest with `403` read as a login error (`IMG-1`) | PASS | `tmp/evidence/M16/logs/m16b-red-pull-error.log` | see below |
| Red first: the answer is lost when a registry needs more than 15 s (`IMG-2`, `DB-2`, `DB-8`) | PASS | `tmp/evidence/M16/logs/m16b-red-slow-registry.log` | see below |
| Red first: unused database images stay on disk (`DB-8`, `DB-9`) | PASS | `tmp/evidence/M16/logs/m16b-red-unused-images.log` | see below |
| Create, inspect and digest check on the VM while each registry connection waits 7 s (`IMG-2`, `DB-2`, `DB-8`) | PASS | `tmp/evidence/M16/logs/m16b-vm-slow-registry.log` | `create answered 202 after 32.4s` |
| Red first: an unreadable variable was saved empty (`APP-1`, `DB-5`) | PASS | `tmp/evidence/M16/logs/m16b-red-env-save.log`, fixed: `tmp/evidence/M16/logs/m16b-green-env-save.log` | see below |
| Red first: the panel's dump form got 415 (`DB-7`, `SEC-3`) | PASS | `tmp/evidence/M16/logs/m16b-red-dump-form.log`, `tmp/evidence/M16/logs/m16b-red-dump-form-browser.log` | see below |
| Red first: every image counted as in use, none was removed (since 0.14.0) | PASS | `tmp/evidence/M16/logs/m16b-red-image-in-use.log` | see below |
| Red first: volume size `0 B` (`VOL-5`) | PASS | `tmp/evidence/M16/logs/m16b-red-volume-size.log` | see below |
| Red first: a long error pushed the form out of the dialog | PASS | `tmp/evidence/M16/logs/m16b-red-dialog-overflow.log` | see below |
| UI: `ui/e2e/databases.test.ts`, 6 tests, axe in both themes, keyboard | PASS | `tmp/evidence/M16/logs/m16b-ci-browser.log` | `34 passed` (whole suite, Chromium, as in CI) |
| `make check` in the CI container | PASS | `tmp/evidence/M16/logs/m16b-ci-make-check.log` | `=== make check passed successfully ===` |
| `DB-8` a missing image is pulled again at start (fixed binary, phone hotspot) | PASS | `tmp/evidence/M16/logs/m16b-vm-risk-missing.log` | `start finished 123.6s state=running`, `data still there` |
| The six panel journeys against the real daemon on the VM | PASS | `tmp/evidence/M16/logs/m16b-vm-walk.log`, `tmp/evidence/M16/logs/m16b-vm-kept-volumes.log` | `now 18.7 … rows 1000`, `old image removed, nothing used it: gone` |
| `DB-7` an update during a dump is refused with the reason, digest unchanged | PASS | `tmp/evidence/M16/logs/m16b-vm-dumplock.log` | `update during the dump: 409 {"error":"This database is being dumped. …"}` |
| `DB-2` create while the image pull takes 3.7 minutes | PASS | `tmp/evidence/M16/logs/m16b-vm-create-slow-pull.log` | see below |
| `DB-9` reboot: both databases and an image app whose images were removed come back by themselves, data intact | PASS | `tmp/evidence/M16/logs/m16b-vm-reboot-proof.log`, `tmp/evidence/M16/logs/m16b-vm-boot-prep.log` | see below |
| Traefik not restarted by dermaga after the reboot (new baseline) | PASS | `tmp/evidence/M16/logs/m16b-vm-reboot-pebble.log`, `tmp/evidence/M16/logs/m16b-vm-reboot-proof.log`, `tmp/evidence/M16/logs/m16b-vm-traefik-final.log` | see below |
| `APP-9` deleting an image app removes its image; two leftover images removed with `podman rmi` | PASS | `tmp/evidence/M16/logs/m16b-vm-image-app-delete.log` | see below |
| Clean-up of every M16 test object on the VM | PASS | `tmp/evidence/M16/logs/m16b-vm-cleanup.log` | `no M16 containers`, `no M16 volumes`, `no M16 secrets`, `no M16 units` |
| Red first: an image cleanup that cannot check an image says nothing | PASS | `tmp/evidence/M16/logs/m16b-red-image-cleanup-warning.log`, fixed: `tmp/evidence/M16/logs/m16b-green-image-cleanup-warning.log` | see below |
| Red first: a database unit's start limit (300 s) is shorter than the pull limit (`DB-2`) | PASS | `tmp/evidence/M16/logs/m16b-red-unit-start-limit.log`, fixed: `tmp/evidence/M16/logs/m16b-green-unit-start-limit.log` | see below |
| Red first: the reconciler starts a live unit whose image is missing (`IMG-2`) | PASS | `tmp/evidence/M16/logs/m16b-red-boot-image-app.log`, `tmp/evidence/M16/logs/m16b-red-pull-and-start.log`, fixed: `tmp/evidence/M16/logs/m16b-green-pull-and-start.log` | see below |
| Red first: the background pull starts a release that is no longer live (DEC-46) | PASS | `tmp/evidence/M16/logs/m16b-red-pull-live-only.log`, fixed: `tmp/evidence/M16/logs/m16b-green-pull-live-only.log` | see below |
| Red first: a new database or app shows "Projects › Database" until a reload (`DB-3`) | PASS | `tmp/evidence/M16/logs/m16b-red-breadcrumb.log`, `tmp/evidence/M16/logs/m16b-red-app-breadcrumb.log`, fixed: `tmp/evidence/M16/logs/m16b-green-breadcrumb.log`, `tmp/evidence/M16/logs/m16b-green-app-breadcrumb.log` | see below |
| Red first: deleting an image app keeps its image (`APP-9`) | PASS | `tmp/evidence/M16/logs/m16b-red-remove-image-app.log`, fixed: `tmp/evidence/M16/logs/m16b-green-remove-image-app.log` | see below |
| A refused update is audited before it shows as failed (race found by CI) | decision recorded | `tmp/evidence/M16/logs/m16b-red-update-audit-ci.log`, `tmp/evidence/M16/logs/m16b-red-update-audit-race.log` | red run from CI only; see below |
| `make check` in the CI container on `1e41498` | PASS | `tmp/evidence/M16/logs/m16b-ci-make-check-1e41498.log` | `=== make check passed successfully ===` |
| Browser suite in the CI container on `1e41498` (Chromium and Firefox) | PASS | `tmp/evidence/M16/logs/m16b-ci-browser-1e41498.log` | `73 passed (2.3m)` |
| `make release VERSION=v0.15.0 RELEASE_TAG=v0.15.0` in the CI container on `d14ce17` | PASS | `tmp/evidence/M16/logs/m16b-release-v0.15.0-version.log`; first attempt: `tmp/evidence/M16/logs/m16b-release-v0.15.0.log` | `dermaga version v0.15.0 (commit d14ce17)`; the first attempt without `VERSION` stopped with `tag v0.15.0 but the build version is v0.14.0-33-gd14ce17` (exit 2), because the commit was not tagged yet |

`m16b-risk-imageapp.log` ends with exit 1: the script gave up after 5 minutes, before the rollback finished on the slow
connection. The rollback itself completed (row "Image app rolls back").

**What "Traefik not restarted" covers.** `test/vm/setup_pebble.sh up`, a test helper, restarted Traefik once after the VM
booted. The baseline was taken after that, so the claim covers only what dermaga did from then on: creating, updating,
linking and deleting databases, deploying, recreating and rolling back apps.

```text
ActiveEnterTimestamp=Thu 2026-12-17 12:48:02 UTC
InvocationID=c4f6cbf0b19645e6b775d605f67d03b9
(m16b-proof-bluegreen.log, the last run)
traefik before: c4f6cbf0b19645e6b775d605f67d03b9
traefik after:  c4f6cbf0b19645e6b775d605f67d03b9
```

### The reboot (build `1ad64cd`, one approved `sudo -S reboot`)

Before the reboot the images of `m16-main`, `m16-old` (`postgres:18`) and of the image app `m16-img`
(`nginx-unprivileged`) were removed with `podman rmi` while their units were stopped (`m16b-vm-boot-prep.log`).

```text
(m16b-vm-reboot-proof.log)
2026-12-18 02:19:24                                   new boot
02:19:32 dermaga: Startup reconciliation complete: … 4 unit(s) started …
02:19:32 dermaga: Pulling the missing image of app-m16-img-r8.service before starting it: …nginx-unprivileged:1.29-alpine@sha256:…
02:22:59 podman[1247]: took=206.610122882s  nginx-unprivileged@sha256:0c79d56a…   (the daemon's pull)
02:23:04 podman[978]:  took=212.279323807s  nginx-unprivileged@sha256:0c79d56a…   (the unit's own pull)
02:23:04 systemd: Started app-m16-img-r8.service
02:25:24 podman[969]:  took=353.264758083s  postgres@sha256:768da55b…
02:25:25 systemd: Started db-m16-old.service
02:25:31 podman[967]:  took=359.469153571s  postgres@sha256:768da55b…
02:25:31 systemd: Started db-m16-main.service
m16-main keep: 1 81dc9bdb52d04dc20036dbd8313ed055                       (same as before the reboot)
m16img http: 200
m16-img containers: 1
ok   database runs / data of the linked app / read through the app / postgis data
```

The reconciliation finished 8 s after boot instead of waiting for the pull. The image app's unit, started by systemd
at boot (`WantedBy=default.target`), has `TimeoutStartSec=30` (its health timeout) and still pulled for 212 s and
started: Podman inside systemd extends the unit's start timeout while it pulls (`EXTEND_TIMEOUT_USEC`). It pulled the
same image at the same time as the daemon, so the image was downloaded twice (known limitation); only one container
ran afterwards. Each database unit (`TimeoutStartSec=960`) pulled its own image for almost 6 minutes and started.

**New Traefik baseline.** `test/vm/setup_pebble.sh up` restarted Traefik once after the boot
(`m16b-vm-reboot-pebble.log`: `traefik restarted (… account reset: yes)`). From then on, through the clean-up, the
install of `1e41498` and the image app delete, it was not restarted:

```text
(m16b-vm-reboot-proof.log, 2026-12-18 09:25 local)   InvocationID=fc73e8eeabad472da03b70e2c9a352b1
(m16b-vm-traefik-final.log, 10:15 local)              dermaga version v0.14.0-31-g1e41498 (commit 1e41498)
                                                      ActiveEnterTimestamp=Fri 2026-12-18 02:19:41 UTC
                                                      InvocationID=fc73e8eeabad472da03b70e2c9a352b1
```

### Create while the pull takes 3.7 minutes

```text
(m16b-vm-create-slow-pull.log)
2026-12-17T23:43:41Z Creating database walk-old (docker.io/library/postgres:18)
2026-12-17T23:47:22Z Database walk-old: create completed
```

`screenshots/vm/failed.png` shows a timeout of the walk script itself (120 s), not of dermaga: the daemon finished the
create above without an error.

### Image app delete and the two leftover images (build `1e41498`)

```text
(m16b-vm-image-app-delete.log)
Untagged: docker.io/sosedoff/pgweb@sha256:8f1ed22e…
Deleted: 7312fa98595737958df41e20f21a2880dd9775f455c6bf76e638024dc755d201
Deleted: 07b85576c3d81a4af276b01839a777750a0eec0ddc986a420a6e4106c8e30dce
both gone
ok   image not on the server before
ok   first release live 27.6s
ok   second release on the same image
ok   app deleted {'success': True}
ok   its image removed
no image cleanup warning
```

`7312fa…` (`nginx-unprivileged`) and `07b855…` (`pgweb`) were left by the image apps deleted in the clean-up, before
the fix; no container used them, so `podman rmi` without `-f` removed them. `alpine` (`3ea06e4cb95e`) stays: no M16
step pulled it, and its origin is not known.

### Download size per image

`Compressed` is the sum of the layers in the amd64 manifest (`tmp/evidence/M16/logs/m16b-image-sizes.log`); `received` is the VM's network counter
around the pull (`tmp/evidence/M16/logs/m16b-pulls.log`, `tmp/evidence/M16/logs/m16b-pull-postgres-again.log`, `tmp/evidence/M16/logs/m16b-pull-pgweb.log`).

| Image | Compressed | Received | On disk |
| --- | --- | --- | --- |
| `postgres:18` (`768da55b…`) | 177.8 MB | 182 MB in 403 s | 506 MB |
| `postgres:18`, second pull after its image was removed | 177.8 MB | 124 MB | 506 MB |
| `postgres:18.0` (`41fc5342…`) | 162.2 MB | 167 MB in 230 s | 463 MB |
| `postgis/postgis:18-3.6` (`4a43e3c3…`) | 239.9 MB | 247 MB in 324 s | 698 MB |
| `nginx-unprivileged:1.29-alpine` (`0c79d56a…`) | 23.1 MB | 23 MB | 55 MB |
| `sosedoff/pgweb:0.16.2` (`8f1ed22e…`) | 71.2 MB | 98 MB, shared with another pull | — |

### m16b-risk-create.log

```text
ok   every process runs as postgres without effective or bounding capabilities 
CapEff:	0000000000000000
CapBnd:	0000000000000000
NoNewPrivs:	1
drwx------ 19 999 999 4096 Dec 17 13:24 /var/lib/postgresql/18/docker
ok   secret readable by postgres (value not printed) 
ok   password not in podman inspect 
ok   control: the same search finds the host name in inspect 
ok   control: wrong password refused 
published ports: none
```

### m16b-risk-prune.log

```text
docker.io/library/postgres:<none> sha256:768da55bc59463b98ff61568830df30af8bd092a37cd58b96de65ce3ceb8b2a1 dangling=false
+ podman image prune -f
(nothing removed)
ok   stopped database's image survives podman image prune -f 
```

Control: `m16b-prune-digest-existing.log` shows the same command removing a dangling image.

### m16b-risk-dump.log

```text
ok   stop refused during a dump {'error': 'This database is being dumped. Try again when that has finished.'}
client disconnected
ok   pg_dump ended inside the container 0.36422133445739746s
ok   lock released 0.3740394115447998s
ok   no dump session left 
[('db_dump', 'Aborted a dump of database m16-main after 5051088 bytes'), …
ok   a full dump afterwards completes 110206783 bytes in 7.6s
```

### Recreate timelines

Times count from the click. The database was probed with one login after another, the app with a new HTTPS connection
every 50 ms.

```text
(m16b-proof-refresh.log)
  +0.72s container died
  +1.13s container start
  no answer for at most 2.29s; work finished +1.63s
(m16b-proof-timeline.log)
  +18.51s r4 died
  +18.96s r5 start
  +24.67s deployment active
  requests: {'200': 531, '502': 114}
  requests started between +18.42s and +24.14s were hit (5.72s)
(m16b-proof-timeline-2.log)
  requests: {'200': 513, '502': 132}
  requests started between +17.55s and +24.21s were hit (6.66s)
```

The app is back after half a second, but the route still points to the removed container until the health check has
passed and Traefik has loaded the new route. Until then each connection waits up to 3.4 s and gets a 502. M15 measured
0.38 s because `oha` had only five connections, all waiting, so few requests were sent and counted. Its 504s fit the same
cause (Traefik giving up on the removed address), but this run did not reproduce a 504. The dialogs now say `~5–10 s`.

### Red runs, before each fix

```text
    pull_test.go:34: connection lost: 1 attempts, registry authentication required (private images are not supported)
    pull_test.go:51: 2 attempts, podman pull failed: signal: killed
    databases_test.go:472: /api/databases: Post "http://127.0.0.1:40005/api/databases": EOF
    database_test.go:565: after a failed update the new image must go and the old one stay
    (red-env-save: what the app page sent)   "key": "OTHER_VAR", "runtime": true, "value": "",
    databases_test.go:510: …/dump from "http://127.0.0.1:7070" as application/x-www-form-urlencoded: got 415, want 200
    recreate_test.go:530: an image nothing uses counts as in use
    pull_test.go:71: size = 0, want 113831936
    (red-dialog-overflow)   Expected: <= 0   Received: 40
    databases_test.go:545: no image cleanup warning in the health checks: …
    database_test.go:622: TimeoutStartSec=300 is shorter than the pull limit 15m0s
    reconciler_test.go:293: started the unit whose image is missing; systemd would pull it within the health timeout
    pull_test.go:110: order [], want pull then start
    pull_test.go:159: r1 is no longer live and must not start (err <nil>)
    pull_test.go:189: the pull of a release replaced meanwhile must report that it did not start it
    (red-breadcrumb, red-app-breadcrumb)   Expected: "/projects/prj_default"   Timeout: 5000ms
    recreate_test.go:582: the image of a deleted image app stays on disk
```

The red message of `reconciler_test.go:293` gave a wrong reason: the reboot showed that Podman extends the start
timeout during a pull. The fix stays, for the reason in DEC-57; the message and the code comments now say so.

**Update audit race, red run from CI only.** CI on `17bb009` failed once in a package no M16 commit had touched:

```text
(m16b-red-update-audit-ci.log, gh run view 50203793676 --log-failed)
--- FAIL: TestStartTamperedChecksumRefusedSEC22 (0.31s)
    manager_test.go:199: audit: []
FAIL	dermaga/internal/update	4.079s
```

`fail()` set the state to failed before it wrote the audit entry; the test waits for the failed state and then reads
the audit log, so it can read between the two steps. 1ad64cd writes the audit entry first. There is no deterministic
red test: the window lies between two statements of one function, with no hook to stop in, and 400 local runs with
`-race` did not hit it (`m16b-red-update-audit-race.log`: `ok dermaga/internal/update 99.517s`). The owner accepted
the CI log as the red evidence (2026-12-18).

The 415, the image counted as in use, the volume size and the dialog were found by walking the panel against the real
daemon. The browser test had answered the dump route itself, so it could not see the 415; it now also sends the
browser's form to the real daemon.

### make release v0.15.0 (`d14ce17`)

(m16b-release-v0.15.0-version.log; recorded after the tag, 2026-12-18)

```text
# Command: tmp/ci/run.sh make release VERSION=v0.15.0 RELEASE_TAG=v0.15.0
# Commit: d14ce17
# Status: clean
sed 's/__DERMAGA_VERSION__/v0.15.0/' install/install.sh > dist/install.sh
grep -qx 'readonly DERMAGA_VERSION="v0.15.0"' dist/install.sh
dist/dermaga-linux-amd64 version | grep -qxF "dermaga version v0.15.0 (commit d14ce17)"
68dbf83786fb8910b8401d578b079cb46fcf9ca4006db5b39af6fea75f5fa5ef  dermaga-linux-amd64
fbaa30b913438b6af8785b2096dc3be57b9a3db0f80ff1d5ff921f6954b7a782  dermaga-linux-arm64
# Exit: 0
```

The first attempt (`m16b-release-v0.15.0.log`, without `VERSION`) built `v0.14.0-33-gd14ce17` and stopped at the
version check with exit 2: the commit was not tagged yet. Nothing else differed between the two runs.

### Commit plans (`scripts/check-commits`, `make check` per commit)

```text
(m16b-check-commits-3.log … -8.log)
PASS static checks: 1 commits, 9 paths
PASS static checks: 2 commits, 7 paths
PASS static checks: 2 commits, 7 paths
PASS static checks: 1 commits, 8 paths
PASS static checks: 1 commits, 1 paths
PASS static checks: 1 commits, 2 paths
(m16b-check-commits-9.log, this docs commit)
PASS static checks: 2 commits, 8 paths
PASS commit 1: docs(reconciler): give the measured reason for the boot pull
PASS commit 2: docs(m16): record the M16b proofs and prepare 0.15.0
```

## M16b: run & view

On `dermaga-vm`: the panel at `https://panel.dermaga.test`, project **Default** → **New database**. A database's tabs are at
`/databases/<id>`; link it from an app's **Variables** tab. Locally: `make test-browser`.

## M16b: screens

In `tmp/evidence/M16/screenshots/`, each as `-wide` (1440) and `-narrow` (390), `-light` and `-dark`; all 40 opened.

| Files | Page | Shows |
| --- | --- | --- |
| `create-dialog-*` | project | **New database** dialog: name, version, optional database and user; fields stack when narrow |
| `project-page-*` | project | two database cards, Running and Failed, "2 services" |
| `overview-*` | database | connection, resources, details, linked apps; one column when narrow |
| `variables-*` | database | a revealed test password, the superuser note, `PGDATA` refused, two extra variables |
| `volumes-*` | database | data volume, **Download dump**, restore command with the PostGIS note |
| `busy-with-a-dump-*` | database | "Dumping", the refused stop with its reason, and the banner that says how to end the dump |
| `logs-*` | database | one live log line, readable "Live" label |
| `advanced-*` | database | image and digest, limits just saved, danger zone |
| `delete-dialog-*` | database | typed name, **Also delete data volume** unticked |
| `app-variables-with-a-link-*` | app | linked database, one shadowed variable, **Redeploy now** |

On the VM, in `tmp/evidence/M16/screenshots/vm/` (1280 wide, light theme; taken by the walk, `m16b-vm-walk.log`), all 13 opened:

| File | Page | Shows |
| --- | --- | --- |
| `1-create-refused` | project | **New database** with `alpine:3` as custom image, refused: "does not declare PG_MAJOR …" |
| `1-created` | database | `walk-gis` overview, Running, PostGIS digest; breadcrumb "Projects › Database" (fixed later, DB-3 row) |
| `2-project` | project | Default, "8 services": image apps, `testapp` and five database cards, all Running |
| `3-variables` | database | credentials hidden, the superuser note, `PGDATA` refused, `LANG` and `TZ` as extra variables |
| `3-logs` | database | live log of `walk-gis` starting PostgreSQL 18.6 and ready for connections |
| `4-busy` | database | Volumes tab, "Dumping": restart refused with its reason, the banner on how to end the dump |
| `4-update-during-dump` | database | `walk-old` Advanced tab, **Check for new digest** refused during the dump |
| `5-stop-dialog` | database | stop dialog naming the linked app `m16-img` |
| `5-delete-dialog` | database | typed name, **Also delete data volume** unticked |
| `6-linked` | app | `m16-img` Variables: linked `walk-gis`, `PGUSER` shadowed by the app's own variable, **Redeploy now** |
| `digest-dialog` | database | "Move walk-old to the new digest?" with the `~2–5 s` warning |
| `digest-updated` | database | `walk-old` Advanced on the new digest `768da55b…`, Running; breadcrumb "Projects › Database › Advanced" |
| `failed` | database | `walk-old` still Creating, "Downloading the image …" note; the walk script's 120 s limit ran out here |

## M16b: how it works

`docs/ARCHITECTURE.md` §5.11. The pages poll every 2 s while open, because create, start, stop and update answer 202.

## M16b: code tour

1. `ui/src/routes/databases/[id]/+layout.svelte`: status, start, stop, restart, the reason of a refusal.
2. `ui/src/routes/databases/[id]/volumes/+page.svelte`: the dump as a form post into a hidden frame.
3. `ui/src/lib/components/organisms/CreateDatabaseDialog.svelte`, `LinkedDatabases.svelte`, `LogStream.svelte`.
4. `ui/e2e/databases.test.ts`: the six journeys.
5. `internal/deploy/pull.go`, `internal/deploy/database.go` (`removeUnusedImage`), `internal/server/volumes.go`
   (`registryContext`): the fixes.

## M16b: decisions & deviations

- DEC-56 (11) and (12): the bugs found on the VM, and the measured interruptions.
- No protecting tags for database images: the check showed they are not needed.
- Browser tests answer the database routes themselves; validation, options and apps come from the real daemon.
- DEC-57: a live image app whose image is missing at startup is pulled by the daemon; database units may start for
  960 s.
- Not raising `TimeoutStartSec` of app units (owner, 2026-12-18): it is also their health deadline (DEC-57).
- The update audit race has no deterministic red test; the CI log is the red evidence (owner, 2026-12-18).
- Test set-up only: Pebble could not reach `169.254.1.2` after this boot, so the test names point to the VM's own address.

## M16b: known limitations

- `pg_restore` into a PostGIS database ends with exit 1 because the image already created two schemas; the page says so.
- At boot, an image app whose image is missing downloads it twice: systemd starts its unit, which pulls, and the daemon
  pulls it too (206.6 s and 212.3 s in parallel on a phone hotspot). Only one container runs. No change in 0.15.0
  (owner, 2026-12-18).
- A database unit at boot pulls its missing image itself, without the daemon's retries and digest check; the
  reconciliation does not wait for it (353 s and 359 s on a phone hotspot).
