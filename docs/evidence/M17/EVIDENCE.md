# Evidence: M17 (0.16.0) — umimaclean live

M17a is split (owner 2026-12-18): **M17a1** = body limit and relay (`SEC-15`), `NET-1`–`NET-3`, `APP-12`, `VOL-8`,
`APP-13`, migration `0011`; **M17a2** = `VOL-9`, `VOL-10`, `DB-10`, `JOB-1`–`JOB-7`. M17b = screens and the umimaclean
VM proof.

## Fixed before M17a1: `SQLITE_BUSY` under concurrent writes (`a926c14`)

CI run 50230644699 on `f4d8904` (docs only) failed one Chromium test: creating an image app answered 500, from
"failed to enqueue deployment: creating deployment: database is locked (5) (SQLITE_BUSY)". A deferred transaction that
reads first and then writes fails at once under WAL when another connection wrote in between; `busy_timeout` does not
apply. Fix: `_txlock=immediate` in the DSN (one-line note in ARCHITECTURE §3, `internal/store`). Red first, then green
five times with the race detector; CI run 50235378319 on `a926c14` is green.

| Criterion | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| CI failure that found it (run 50230644699) and the green run on the fix (50235378319) | PASS | `tmp/evidence/M17/logs/m17-ci-run-50230644699.log` | see below |
| Red first: concurrent write transactions fail with `SQLITE_BUSY` | PASS | `tmp/evidence/M17/logs/m17a1-red-txlock.log` | see below |
| Green: `go test -count=5 -race` | PASS | `tmp/evidence/M17/logs/m17a1-green-txlock.log` | `ok dermaga/internal/store 5.684s` |
| `make check` in the CI container per commit | PASS | `tmp/evidence/M17/logs/m17-check-commits-txlock.log` | `# Exit: 0` |

### m17-ci-run-50230644699.log

```text
2026-12-18T05:17:02.0880394Z     Error: expect(received).toBe(expected) // Object.is equality
2026-12-18T05:17:02.0880948Z     Expected: 201
2026-12-18T05:17:02.0881264Z     Received: 500
2026-12-18T05:17:02.0882561Z     > 120 | 		expect(createdResp.status()).toBe(201)
2026-12-18T05:17:02.0898735Z   1 failed
--- run 50235378319 (a926c14)
{"conclusion":"success","headSha":"a926c1491b38b717fbfd23de7142e0ee5ee780ab","jobs":[{"conclusion":"success","name":"Browser (Chromium)"},{"conclusion":"success","name":"Check \u0026 Build"}]}
```

### m17a1-red-txlock.log

```text
--- FAIL: TestConcurrentWriteTransactionsWaitInsteadOfBusy (0.08s)
    txlock_test.go:49: deployment dep_1_0: database is locked (5) (SQLITE_BUSY)
    txlock_test.go:49: deployment dep_1_2: database is locked (517)
    txlock_test.go:54: 111 of 240 writes failed
# Exit: 1
```

## M17a1: acceptance criteria

Working tree on `a926c14` (dirty: the suggested commits). Go tests ran in the CI container image `dermaga-ci`
without network: the host's Go module cache mounted read-only, `GOPROXY=off`, `GOFLAGS=-mod=readonly`.

| Criterion (req ID) | Status | Log file | Excerpt (≤20 lines) |
| --- | --- | --- | --- |
| `SEC-15` every route refuses a body over 1 MiB (loopback, panel, unknown route), the webhook keeps 25 MiB — red | PASS | `tmp/evidence/M17/logs/m17a1-red-bodylimit-relay.log` | see below |
| `SEC-15` green | PASS | `tmp/evidence/M17/logs/m17a1-green-bodylimit.log` | `ok dermaga/internal/server` |
| Relay: three 10 MiB parts over one keep-alive connection (the old 25 MiB cap reset part 3) — red | PASS | `tmp/evidence/M17/logs/m17a1-red-relay.log` | see below |
| Relay green | PASS | `tmp/evidence/M17/logs/m17a1-green-relay.log` | `ok dermaga/cmd/dermaga` |
| `NET-3` reserved names and prefixes — red / green | PASS | `m17a1-red-net3.log` / `m17a1-green-net3.log` | see below |
| `NET-1`/`APP-12`/`VOL-8` unit rendering: `NetworkAlias=`, `Exec=` quoting, `:ro,U` (goldens) — red / green | PASS | `m17a1-red-quadlet.log` / `m17a1-green-quadlet.log` | see below |
| `NET-1`/`APP-12` release spec carries alias and the release's command; a colliding old name gets none — red | PASS | `tmp/evidence/M17/logs/m17a1-red-deploy-spec.log` | see below |
| `VOL-8` attachment's read-only reaches the unit (deploy and reconciler share one mapping) — red | PASS | `tmp/evidence/M17/logs/m17a1-red-volume-mounts.log` | see below |
| `NET-1` database unit has `NetworkAlias=<name>` — red | PASS | `tmp/evidence/M17/logs/m17a1-red-db-alias.log` | see below |
| `NET-2` internal-only app recreates, never gets a route, unit has its alias — red / green | PASS | `m17a1-red-internal-only.log` / `m17a1-green-internal-only.log` | see below |
| `NET-2` reconciler: no route at startup, a leftover route removed — red / green | PASS | `m17a1-red-reconciler-internal.log` / `m17a1-green-reconciler-internal.log` | see below |
| API `NET-1`–`NET-3`, `APP-12`, `VOL-8`: create internal only, switch with typed name, domains refused on internal, command save rules, read-only attach, database names and address, 401 without session — red / green | PASS | `m17a1-red-api-net-all.log` / `m17a1-green-api-net.log` | see below |
| `APP-13` references resolve at deploy, rollback keeps the release's values, missing target stops the deploy — red / green | PASS | `m17a1-red-references-deploy.log` / `m17a1-green-references-deploy.log` | see below |
| `APP-13` API: options per project, save rules, masking, Reveal (audited), referenced app and database cannot be deleted — red / green | PASS | `m17a1-red-references-api.log` / `m17a1-green-references-api.log` | see below |
| `APP-13` store: triggers refuse unknown kinds and fields; delete refused while referenced (written after the code) | PASS | `tmp/evidence/M17/logs/m17a1-green-references-store.log` | `ok dermaga/internal/store` |
| `APP-12` empty argument refused (found on `dermaga-vm`, below) — red / green | PASS | `m17a1-red-empty-arg.log` / `m17a1-green-empty-arg.log` | see below |
| Migration `0011` on a copy of the `dermaga-vm` database: every row kept, no foreign key violation | PASS | `tmp/evidence/M17/logs/m17a1-vm-db-migration.log` | see below |
| `dermaga-vm` (no pulls): renderer's `Exec=` reaches the container literally; `NetworkAlias=` resolves on `web`; negative control | PASS | `tmp/evidence/M17/logs/m17a1-vm-exec-alias-3.log` | see below |
| `dermaga-vm`: Quadlet drops an empty `Exec=` argument | PASS (finding) | `tmp/evidence/M17/logs/m17a1-vm-exec-alias.log` | see below |
| gofmt, `go vet`, staticcheck, `go test -race ./...`, firewall test, `check-policy` in the CI container (offline) | PASS | `tmp/evidence/M17/logs/m17a1-go-check.log` | `# Exit: 0` |
| `svelte-check`, prettier and the Tailwind lint on the generated types and `EnvEditor.svelte` (host, existing `node_modules`) | PASS | `tmp/evidence/M17/logs/m17a1-ui-check-host.log` | `0 ERRORS 0 WARNINGS` |
| Each suggested commit on its own: `go build`, `go vet`, `go test ./...` in the CI container (offline) | PASS | `tmp/evidence/M17/logs/m17a1-per-commit-go.log` | `commit 1: PASS (20 packages ok)` … `commit 6: PASS (20 packages ok)` (commit 7 is docs) |
| `scripts/check-commits --print-fish`: static checks | PASS | — | `PASS static checks: 7 commits, 54 paths` |
| Full `make check` per commit (bun install, `govulncheck`, `bun audit`) | NOT RUN | — | needs network: `scripts/check-commits tmp/evidence/M17/m17a1.plan` |
| Browser suite | NOT RUN | — | GitHub CI runs it on push; locally only one browser at a time: `cd ui; bun x playwright test --project=chromium` |

### m17a1-red-bodylimit-relay.log

```text
--- FAIL: TestOversizedBodyRefusedOnEveryRoute_SEC15 (0.29s)
        bodylimit_test.go:41: status 401, want 413 (body: {"success":false,"error":"Invalid password"}
        bodylimit_test.go:41: status 200, want 413 (body: {"success":true}
        bodylimit_test.go:41: status 401, want 413 (body: {"success":false,"error":"Invalid password"}
        bodylimit_test.go:41: status 404, want 413 (body: 404 page not found
FAIL	dermaga/internal/server	0.319s
```

### m17a1-red-relay.log

```text
--- FAIL: TestRelayPassesManyPartsOverOneKeepAliveConnection (0.02s)
    relay_test.go:59: part 3: Put "http://127.0.0.1:38477/upload": readfrom tcp 127.0.0.1:44302->127.0.0.1:38477: write tcp 127.0.0.1:44302->127.0.0.1:38477: write: connection reset by peer
FAIL	dermaga/cmd/dermaga	0.027s
```

The owner's wording was two 10 MB parts; two parts (20 MiB) stay under the old 25 MiB cap and pass on 0.15.0, so the
test sends three.

### m17a1-red-net3.log

```text
--- FAIL: TestAliasConflict_NET3 (0.00s)
    name_test.go:77: AliasConflict("traefik") = false, want true
    name_test.go:77: AliasConflict("pebble") = false, want true
    name_test.go:80: ValidateNewService("pebble") = <nil>
    name_test.go:77: AliasConflict("app-shop") = false, want true
```

### m17a1-red-quadlet.log

```text
--- FAIL: TestQuadletGolden (0.00s)
        quadlet_test.go:176: mismatch in golden test internal-command-readonly:
        quadlet_test.go:176: mismatch in golden test command-escaping:
FAIL	dermaga/internal/quadlet	0.006s
```

### m17a1-red-deploy-spec.log, m17a1-red-volume-mounts.log, m17a1-red-db-alias.log

```text
--- FAIL: TestContainerSpecForAliasAndCommand_NET1_APP12 (0.00s)
    release_test.go:18: alias = "", want osrm
    release_test.go:22: command = [], want ["osrm-routed" "--algorithm" "ch" "/data/bandung raya.osrm"]
--- FAIL: TestVolumeMountsCarryReadOnly_VOL8 (0.00s)
    release_test.go:49: mounts = [{VolumeName:tiles MountPath:/app/public/tiles ReadOnly:false} {VolumeName:uploads MountPath:/app/storage/uploads ReadOnly:false}], want [...]
--- FAIL: TestDatabaseUnitHasNetworkAlias_NET1 (0.16s)
    database_test.go:635: no NetworkAlias=main in:
```

### m17a1-red-internal-only.log, m17a1-red-reconciler-internal.log

```text
--- FAIL: TestInternalOnlyAppRecreatesWithoutRoute_NET2 (0.08s)
    internal_test.go:66: status "failed" (error "rendering traefik route: validating app spec: at least one domain is required; ...")
--- FAIL: TestReconcile_InternalOnlyAppHasNoRoute_NET2 (0.02s)
    reconciler_test.go:1232: the internal-only app still has a route; report &{...}
    reconciler_test.go:1242: a later start wrote the route again
```

The reconciler test's red run disabled the two `InternalOnly` branches in `internal/reconciler` for that run only.

### m17a1-red-api-net-all.log

```text
--- FAIL: TestCreateAppRefusesAliasNames_NET3 (0.10s)
    network_test.go:37: hook-relay: 201 {"app":{...,"name":"hook-relay",...}}
--- FAIL: TestCreateInternalOnlyAppWithCommand_NET2_NET1_APP12 (0.09s)
    network_test.go:50: internal-only with a domain: 201 {"app":{...}}
--- FAIL: TestExistingCollidingNameShowsAliasProblem_NET3 (0.07s)
    network_test.go:114: address "" problem ""
--- FAIL: TestAttachReadOnlyVolume_VOL8 (0.07s)
--- FAIL: TestDatabaseAliasNames_NET3_NET1 (0.08s)
    network_test.go:191: app-main: 202 {"id":"db_9f9ba6c8688d917c7d8d659c","name":"app-main",...}
    network_test.go:196: address "" problem ""
```

`TestSwitchInternalOnly_NET2` failed in that run on its app name `web`, which `SEC-17` reserves; it uses `site` now.

### m17a1-red-references-deploy.log, m17a1-red-references-api.log

```text
--- FAIL: TestEnvReferencesResolveAtDeploy_APP13 (0.21s)
    database_test.go:678: release env keys [KEY], want [DB_DATABASE DB_HOST DB_PASSWORD DB_PORT KEY OSRM_URL]
--- FAIL: TestEnvReferencesAPI_APP13 (0.11s)
    references_test.go:35: options without a session: 404
    references_test.go:38: decoding 404 page not found
```

Both red runs disabled the new code for that run only: the reference loop in `EffectiveEnv`, and in `internal/server`
the options route, `envReferences` and `withReferences`.

### m17a1-red-empty-arg.log

```text
--- FAIL: TestEmptyCommandArgumentRefused_APP12 (0.00s)
    quadlet_test.go:265: SplitCommand("a ''") = ["a" ""], want an error
    quadlet_test.go:265: SplitCommand("a \"\" b") = ["a" "" "b"], want an error
    quadlet_test.go:265: SplitCommand("'' a") = ["" "a"], want an error
    quadlet_test.go:270: a unit with an empty argument was rendered
```

### m17a1-vm-db-migration.log

```text
BEFORE version: 10 counts: map[app_database_links:0 app_volumes:0 apps:1 audit_logs:737 databases:0 deployments:4 domains:1 env_versions:1 environments:1 github_installations:1 github_repositories:2 projects:1 schema_migrations:10 sessions:465 settings:20 volumes:0 webhook_deliveries:1]
AFTER version: 11 counts: map[app_database_links:0 app_volumes:0 apps:1 audit_logs:737 databases:0 deployments:4 domains:1 env_references:0 env_versions:1 environments:1 github_installations:1 github_repositories:2 projects:1 schema_migrations:11 sessions:465 settings:20 volumes:0 webhook_deliveries:1]
foreign_key_check violations: 0
PASS
```

The copy is the `dermaga.db.before-dev` backup that `store.Open` wrote from the VM's live database (schema 10) before
the first attempt, whose checker still expected version 10. The copies were deleted afterwards.

### m17a1-vm-exec-alias.log (Podman 5.4.2; units from the goldens, image swapped for a local alpine, `Pull=never`)

The unit's `Exec="sh" "-c" "echo \"a b\" $$HOME 100%% \\ 'x'" ""` became, without the last empty argument:

```text
--- generated ExecStart (exec)
ExecStart=/usr/bin/podman run --name m17-spike-exec ... --cap-drop all docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf sh -c "echo \"a b\" $$HOME 100%% \\ 'x'"
--- generated ExecStart (alias)
ExecStart=/usr/bin/podman run --name m17-spike-alias ... --network-alias m17-alias-test --init --network web ... sleep 300
```

### m17a1-vm-exec-alias-3.log

```text
--- exec output from the journal (want: a b /root 100%  x)
a b /root 100%  x
--- alias resolves on web from another container
Name:	m17-alias-test.dns.podman
Address: 10.89.0.18
--- negative control: name without alias
nslookup exit=1
--- cleanup
residue: none
```

`$HOME` reached `sh` literally (the shell in the container expanded it), `%` and the backslash too. The VM was off
after the host's reboot; it was started for these checks (then `setup_pebble.sh dermaga-vm up`, PASS) and shut down
again.

## Code tour (M17a1)

1. `internal/server/server.go`: `limitBody` and `bodyLimit` (`SEC-15`), on the loopback and the panel handler.
2. `cmd/dermaga/main.go`: `serveRelay` copies without a byte limit.
3. `internal/name/name.go`: `AliasConflict`, `NetworkAlias`, `ValidateNewService` (`NET-1`, `NET-3`).
4. `internal/quadlet/command.go`: `SplitCommand`, `ValidateCommand`, `execValue` (`APP-12`); `render.go`/`database.go`:
   `NetworkAlias=`, `Exec=`, `:ro,U`.
5. `internal/store/migrations/0011_m17_umimaclean.sql`, `internal/store/references.go`, `apps.go` (`InternalOnly`,
   `SetNetwork`, `UpdateAppEnv`), `volumes.go` (`ReadOnly`).
6. `internal/deploy/release.go` (`ContainerSpecFor`), `pull.go` (`VolumeMounts`), `deploy.go` (recreate for internal
   only), `route.go` (no route, `MakeInternal`), `database.go` (`EffectiveEnv`, `ResolveReference`).
7. `internal/reconciler/reconciler.go`, `switch.go`: no route for internal-only apps.
8. `internal/server/network.go` (`PUT /api/apps/{id}/network`), `references.go`
   (`GET /api/apps/{id}/reference-options`), `apps.go`, `volumes.go`, `databases.go`, `domains.go`.

## Decisions & deviations (M17a1)

- An empty start-command argument is refused (PRD `APP-12` amended): Quadlet drops it, which would shift the arguments.
- A database reference's `host` is the container name `db-<name>`, which works with or without the alias: after the
  upgrade the reconciler rewrites a database's unit with the alias but does not restart a running database, so the
  alias answers from its next restart.
- A referenced value is masked like every other variable of the app, including non-secret ones such as a port; this is
  how typed variables are masked today.
- References are added in Variables once the app exists; the create request refuses them.
- The Variables editor (`EnvEditor.svelte`) sends a reference back as a reference when it saves; before, it would have
  revealed it and saved the value as typed text. The editor's reference UI (Insert reference) is M17b.
- The name `web` is reserved by `SEC-17`, so umimaclean's web app needs another name in M17b.
