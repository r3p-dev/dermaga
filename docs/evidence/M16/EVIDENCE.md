# Evidence: M16 (0.15.0) — Databases: PostgreSQL

Commit under review: working tree on `163c104` (dirty: the suggested commits below). Checkpoint: M16a (backend; no UI).

## Acceptance criteria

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
| A real database: start without capabilities, secret readable, `podman inspect` without the password, dump and restore, aborted dump, reboot | NOT RUN | — | M16b, on `dermaga-vm` |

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

See `tmp/evidence/M16/m16a.plan`; summary lines of `scripts/check-commits` are in the hand-off report.
