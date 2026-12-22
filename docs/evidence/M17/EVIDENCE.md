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

## M17a1 follow-ups (owner review 2026-12-22, before M17a2)

The suggested commits were pushed as `3e2338d..ab46a2b`; CI run 50971199768 on `ab46a2b` is green (Check & Build,
Chromium 38 passed). The owner did not want the full per-commit `make check` over the phone hotspot; GitHub CI is the
gate.

| Criterion | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| `APP-13` e2e: editing another variable keeps a database password reference; red on `1646082` (before `21c2c54`) | PASS | `tmp/evidence/M17/logs/m17a2-red-e2e-envref.log` | see below |
| Same e2e green on `21c2c54` (Chromium only, one browser, `CI=1` to select it locally) | PASS | `tmp/evidence/M17/logs/m17a2-green-e2e-envref.log` | `1 passed (1.7s)` |
| `APP-13` store test can fail: delete guard disabled | PASS | `tmp/evidence/M17/logs/m17a2-red-references-store-delete.log` | see below |
| `APP-13` store test can fail: migration `0011`'s triggers removed | PASS | `tmp/evidence/M17/logs/m17a2-red-references-store-triggers.log` | see below |
| Both restored (`git diff` empty), test green again | PASS | `tmp/evidence/M17/logs/m17a2-green-references-store.log` | `# Exit: 0` |
| `SEC-15` every registered route (read from the package source) has its limit, 413 one byte over it on loopback and panel | PASS | `tmp/evidence/M17/logs/m17a2-green-routes-bodylimit.log` | `93 routes checked on the loopback and the panel socket` |
| The route test fails when the panel loses its limit | PASS | `tmp/evidence/M17/logs/m17a2-red-routes-bodylimit-panel.log` | see below |
| The route test fails when a route gets a larger limit that is not named | PASS | `tmp/evidence/M17/logs/m17a2-red-routes-bodylimit-unnamed.log` | see below |

The e2e answers the panel's requests itself: creating a database needs a registry and Podman, which the browser
tests must not reach (as in `databases.test.ts`). What the daemon stores is covered by `TestEnvReferencesAPI_APP13`.
The test runs both the old and the fixed tree, each built from `git archive` of the commit with the test added.

Routes that need more than 1 MiB: only `POST /hooks/github-app` (25 MiB, GitHub's limit); M17a2 added
`PUT /api/uploads/{id}/parts` (10 MiB, `VOL-9`), and the test refused it until it was named (below). The largest JSON any
handler reads is 256 KiB: create app with its variables, Variables save and bulk paste, database variables. There is no
settings import, and the GitHub manifest callback reads at most 64 KiB. `daemon.sock` (CLI recovery) is not an HTTP
route; its file mode (0600) is its authentication.

### m17a2-red-e2e-envref.log (tree `1646082`)

```text
    Error: expect(received).not.toContain(expected) // indexOf
    Expected substring: not "f3a9c1d27be84e6a90c5d1e2b3a4f5c6"
    Received string:        "{\"env\":[{\"key\":\"DB_PASSWORD\",\"value\":\"f3a9c1d27be84e6a90c5d1e2b3a4f5c6\",\"runtime\":true,\"build_time\":false},...
    > 277 | 		expect(JSON.stringify(saved[0])).not.toContain(password)
  1 failed
```

The password is a fixed test value of the mocked reveal, not a real credential.

### m17a2-red-references-store-delete.log, m17a2-red-references-store-triggers.log

```text
--- FAIL: TestEnvReferencesStore_APP13 (0.02s)
    references_test.go:43: delete referenced database: <nil>
    references_test.go:49: delete after the referring app is gone: record not found
--- FAIL: TestEnvReferencesStore_APP13 (0.02s)
    references_test.go:29: {AppID: VarName:A TargetKind:database TargetID:db_main Field:address TargetName:} stored: <nil>
    references_test.go:29: {AppID: VarName:A TargetKind:app TargetID:app_x Field:password TargetName:} stored: <nil>
    references_test.go:29: {AppID: VarName:A TargetKind:volume TargetID:vol_x Field:host TargetName:} stored: <nil>
```

### m17a2-red-routes-bodylimit-panel.log, m17a2-red-routes-bodylimit-unnamed.log

```text
    routes_bodylimit_test.go:119: POST /api/auth/login on panel: 1048577 bytes answered 400, want 413
    routes_bodylimit_test.go:119: POST /api/auth/logout on panel: 1048577 bytes answered 200, want 413
    (93 such lines)
    routes_bodylimit_test.go:104: PUT /api/apps/{id}/env: limit 2097152, want 1048576 (a larger limit must be named in raisedBodyLimits)
```

## M17a2 (uploads, Download volume, Restore dump, jobs)

Go tests ran offline in the CI container (`DERMAGA_CI_OFFLINE=1 tmp/ci/run.sh`, host module cache read-only, no
network). The browser suite, the UI dependency install, `govulncheck`, `bun audit` and `dermaga-vm` did not run: no
screens are part of M17a2, and the VM proof is M17b. Each new test was written before its code (the store and
`volextract` red runs below) or shown to fail with its guard disabled in a copy of the tree (the working tree untouched).

| Criterion | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| Migration `0012`: store tests red without the migration | PASS | `tmp/evidence/M17/logs/m17a2-red-store-uploads-jobs.log` | `no such table: uploads`, `jobs`, `db_restores` |
| Store green with `0012` (schema version 12 in every version test) | PASS | `tmp/evidence/M17/logs/m17a2-green-store.log` | `# Exit: 0` |
| `VOL-9` unpacking red against a stub that writes nothing | PASS | `tmp/evidence/M17/logs/m17a2-red-volextract.log` | `gz=false: result {Files:0 Bytes:0}` |
| `VOL-9` unpacking green: tar and gzip, symlinks and hard links inside, set-user-ID cleared, Keep/Replace, escapes refused with nothing written, a symlink already in the volume cannot lead out, single files, free-space floor | PASS | `tmp/evidence/M17/logs/m17a2-green-volextract.log` | `# Exit: 0` |
| The escape test fails when the entry check is off | PASS | `tmp/evidence/M17/logs/m17a2-red-volextract-nocheck.log` | `symlink absolute: written despite the refusal` |
| `SEC-15` route test refuses the new 10 MiB part route until it is named | PASS | `tmp/evidence/M17/logs/m17a2-red-routes-bodylimit-parts.log` | see below |
| SIGKILL to `podman exec` leaves the command in the container, SIGTERM ends it (podman 6.2.1, development machine) | PASS | `tmp/evidence/M17/logs/m17a2-podman-exec-signal-probe.log` | see below |
| Full Go check: `gofmt -s`, `go vet`, staticcheck, `go test -race ./...`, firewall test, `check-policy` | PASS | `tmp/evidence/M17/logs/m17a2-go-check.log` | `# Exit: 0` |
| Guard-disabled runs: each of 12 guards removed in a copy, its test fails | PASS | `tmp/evidence/M17/logs/m17a2-red-mut-*.log` | table below |
| Per-commit Go build, vet and tests on each of the 9 suggested commits | PASS | `tmp/evidence/M17/logs/m17a2-per-commit-go.log` | `commit 9: PASS (21 packages ok)` |
| Browser tests, VM proof, `make release` | NOT RUN | | M17b |

| Guard disabled | Test that failed | Excerpt |
| --- | --- | --- |
| Part SHA-256 check | `TestUploadIntoVolume_VOL9` | `wrong SHA-256: 200 {"received":1000}` |
| Part offset check (the store's conditional update still refuses it) | `TestUploadIntoVolume_VOL9` | `refused parts changed the staged file` |
| No upload while the app's lock is held | `TestUploadRefusals_VOL9` | `upload while the app is locked: 201` |
| Disk check before an upload | `TestUploadRefusals_VOL9` | `too big for the disk: 201` |
| Restore output masking | `TestRestoreDump_DB10` | `output not masked` |
| Pre-restore dump before the restore | `TestRestoreDump_DB10` | `restores {... PreDumpBytes:0 ...}` |
| Pre-restore dump deleted with the database | `TestRestoreDump_DB10` | `the pre-restore dump outlived its database` |
| No overlapping job runs | `TestJobRuns_JOB2_JOB3_JOB4_JOB5` | `overlapping Run now: 202` |
| At most once a minute | `TestJobsCreateAndTimers_JOB1_JOB6_JOB7` | `"fast" / "*:*:0/10": 201` |
| `Persistent=true` in the timer | `TestJobsCreateAndTimers_JOB1_JOB6_JOB7` | `timer lacks "Persistent=true\n"` |
| Timers removed with the app | `TestJobsCreateAndTimers_JOB1_JOB6_JOB7` | `the timer outlived its app` |
| tar exit code 1 (file changed while read) completes the download | `TestDownloadVolume_VOL10` | `"changed": ... EOF` |

The first runs of the masking and pre-restore mutations failed to build (my mutation, not the test); they were
corrected and run again, and only those reruns are counted. The offset mutation first passed: the test checked only the
status code, which the store's conditional update also returns. The test now also checks the answer and that the staged
file is unchanged; the rerun fails as shown.

### m17a2-red-routes-bodylimit-parts.log

```text
    routes_bodylimit_test.go:104: PUT /api/uploads/{id}/parts: limit 10485760, want 1048576 (a larger limit must be named in raisedBodyLimits)
    routes_bodylimit_test.go:119: PUT /api/uploads/{id}/parts on loopback: 1048577 bytes answered 401, want 413
```

### m17a2-podman-exec-signal-probe.log

```text
podman version 6.2.1
SIGKILL to podman exec: rc=137
processes in the container:
1 sleep 300
2 sh -c sleep 120
3 sleep 120
SIGTERM to podman exec: rc=124
processes in the container:
1 sleep 300
2 sh -c sleep 120
3 sleep 120
```

After SIGTERM, `sleep 121` is gone; the `sleep 120` left behind by SIGKILL still runs. `dermaga-vm` has Podman 5.4.2:
the same check runs there in M17b before the job proof.

## Code tour (M17a2)

1. `internal/store/migrations/0012_m17_uploads_jobs.sql`, `internal/store/uploads.go` (uploads, restore history),
   `internal/store/jobs.go`.
2. `internal/volextract/extract.go`: the check pass, then the write pass through `os.Root`.
3. `internal/host/host.go`: `RunInterruptible`, `ExitCode`.
4. `internal/deploy/upload.go` (`StartUpload`, `WriteUploadPart`, `CompleteUpload`, `unpackUpload`, `SweepUploads`,
   the DISK reserve), `volume_download.go`, `restore.go`, `jobs.go`; `deploy.go` (start-up clean-up, `removeAppJobs`),
   `database.go` (pre-restore dump deleted with the database, `LockDBRestore`).
5. `internal/server/uploads.go`, `jobs.go`, `server.go` (routes, `bodyLimit`, octet-stream only for parts, `job-run` on
   `daemon.sock`).
6. `cmd/dermaga/volume_job.go`: `volume-extract`, `job run`.

## Decisions & deviations (M17a2)

- The **DISK reserve** is 5 % of the file system: new builds already stop at 95 % used (`DISK-3`).
- Unpacking an archive cannot be cancelled once it started (files written so far would stay); Cancel works while parts
  are sent and during a restore. Asked as an open question.
- A job's run starts in the background; `dermaga job run` returns at once. A timer that fires while the daemon is not
  running loses that run (the service fails in the journal); `Persistent=true` covers only a server that was off.
- A command that ignores SIGTERM keeps running in the container after the time limit kills the `podman exec` client.
  *(Updated in M17b, `6b112f4`: Podman 5.4.2 on Debian 13 does not forward SIGTERM from `podman exec` into the container. `RunInterruptible` now tags `podman exec` with `DERMAGA_EXEC_TOKEN` and signals its host process group from `podman unshare` — TERM, then KILL after 10 s. Known limit: a job command that calls `setsid()` leaves the tagged group and is not stopped.)*
- The pre-restore dump and the upload staging are counted by `df` like any file; they are not a separate `DISK-3`
  category.
- `daemon.sock` reads its JSON request without a size limit, as before; it is not HTTP and its file mode (0600) is the
  boundary. Unchanged.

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

## M17b checkpoint c follow-ups (UI, upload tests, screenshots)

- `check-policy` on `7b3ae56` failed because `ui/e2e/m17-umimaclean.test.ts` mocked `docker.io/postgis/postgis:18-3.7` without a digest; changed to `registry.example.test/postgis/postgis:18-3.7` (matching `databases.test.ts`). `scripts/check-policy` passes locally.
- App tab `"Jobs"` renamed to `"Scheduled"` (route stays `/apps/[id]/jobs`).
- **Red-first e2e on `801448d` (before UI):** `tmp/evidence/M17/logs/m17b-c-red-e2e-801448d.log` — `4 failed` (Jobs/Scheduled, Volumes unpacking/SHA-256, Database internal address/Restore dump, Variables Insert reference).
- **Resumable upload tests (`ui/e2e/m17-umimaclean.test.ts`):** retry + shrink (`10 MiB` → `5 MiB` on 502), resume from server `received` offset (never `0`), and immediate SHA-256 mismatch error (`400`).
  - Red-first (`tmp/evidence/M17/logs/m17b-c-red-upload-sha-attempts.log`): the SHA-256 mismatch test caught a real bug — `UploadPanel.svelte` retried and shrank part sizes on `400` (`Expected: 1, Received: 5`). Fixed to throw `400`/`401`/`403`/`404`/`413`/`507` immediately.
  - Green (`tmp/evidence/M17/logs/m17b-c-green-e2e-all.log`): `7 passed` (Chromium, axe WCAG AA light & dark).
- **Screenshots (light, `1440x900`, real `umimaclean` data on `dermaga-vm`, no secrets visible):**
  - `tmp/evidence/M17/screens/apps-umimaclean-scheduled.png` — Scheduled tab, 1440 wide, light: `migrate` (`Manual (Run now only)`), `payments-remind` (`*:0/15`), `photos-prune` (`daily`), `Etc/UTC (WIB is UTC+7)`, all `succeeded`.
  - `tmp/evidence/M17/screens/apps-umimaclean-volumes.png` — Volumes tab, 1440 wide, light: `umimaclean-tiles` (`Read-only`), `UploadPanel` open, `umimaclean-uploads`, `Read-only mount` checkbox, `All server volumes`.
  - `tmp/evidence/M17/screens/apps-umimaclean-variables.png` — Variables tab, 1440 wide, light: all 20 vars masked, `pgmain.*` / `osrm.address` pills, `Insert reference` picker open.
  - `tmp/evidence/M17/screens/apps-umimaclean-advanced.png` — Advanced tab, 1440 wide, light: `Start command`, `Network access` (`Public`, typed confirmation disabled), headers/middleware/project/danger zone.
  - `tmp/evidence/M17/screens/databases-pgmain-overview.png` — Database Overview, 1440 wide, light: `db-pgmain`, `5432`, `Internal address: pgmain:5432`, PostGIS digest and live resource stats.
  - `tmp/evidence/M17/screens/databases-pgmain-volumes.png` — Database Volumes, 1440 wide, light: `Download dump`, `Restore dump` with `Free disk space: 14.78 GiB (5% reserve: 997.6 MiB, usable: 13.80 GiB)`, `Last pre-restore dump: 3.4 KiB`, and `osm-import.dump · succeeded`.

## M17b checkpoint d (full panel proof, seed, rollback, Traefik upload)

- **Breadcrumb fix:** `ui/src/routes/+layout.svelte` maps route segment `jobs` to `Scheduled` (matching the tab label); asserted inside both `<nav aria-label="Service sections">` and `<nav aria-label="breadcrumb">` in `ui/e2e/m17-umimaclean.test.ts` (`1 passed (4.0s)`).
- **umimaclean redeploy & owner seed (`46536ef`):** `tmp/evidence/M17/logs/m17b-d-seed.log`
  - `ADMIN_INITIAL_PASSWORD` generated locally in gitignored `tmp/umimaclean-admin-password` (0600, never printed); `ADMIN_PHONE=081298765432` set via panel API.
  - Redeployed `umimaclean` `r5` (`commit=46536efc35b2`, `status=active`).
  - Manual job `seed` (`node ace db:seed`):
    - Run 1: `status=succeeded`, `exit_code=0`, `contains_password=False`, output: `Akun pemilik dibuat: +62 812 9876 [MASKED] -> /staf/masuk (ganti kata sandi setelah masuk)`.
    - Run 2: `status=succeeded`, `exit_code=0`, `contains_password=False`, output: `Data awal sudah ada; seeder produksi tidak dijalankan lagi.`.
- **Dashboard sign-in & screenshot:** `tmp/evidence/M17/logs/m17b-d-umimaclean-signin.log`
  - Signed in at `https://umimaclean.dermaga.test/staf/masuk` → `/admin`.
  - `tmp/evidence/M17/screens/umimaclean-dashboard.png` — Umima.Clean owner dashboard, 1440 wide, light: `Selamat datang, Pemilik`, summary cards (`Rp0`, `0`), recent staff activity (`Masuk ke sistem`), no secrets visible.
- **Remove `ADMIN_INITIAL_PASSWORD`, redeploy `r6`, seed no-op, rollback:**
  - `tmp/evidence/M17/logs/m17b-d-remove-pw-rollback.log`: removed `ADMIN_INITIAL_PASSWORD`, redeployed `r6` (`status=active`).
  - `tmp/evidence/M17/logs/m17b-d-seed-noop-rollback.log`: `seed` still `succeeded` (`exit_code=0`, no-op). `rollback-preview` (`200`) and rollback `r6` → `r5` (`r7`, `trigger=rollback`, `status=active`).
- **Upload over Traefik HTTPS (`panel.dermaga.test`, 1 MiB adapted parts):** `tmp/evidence/M17/logs/m17b-d-traefik-upload.log`
  - Uploaded 3.15 MiB `.tar` in 1 MiB parts via `PUT /api/uploads/{id}/parts` through Traefik + `hook-relay`.
  - `status=done`, `server_sha256=d5e03e0b13f655100a190efdaca89002369607cc1e4211676f42faebf5adfe93`, `match=True`.
- **Reboot proof:** pending explicit owner approval (`ssh dermaga-vm 'sudo -S reboot' < tmp/vm-admin-password`).

### Post-rollback secret note, browser upload proof, and reboot proof

- **CI `5ef4823` fix:** `TestRestoreDump_DB10` failed in run `51055658583` (`409` deleting DB before restore lock released); fixed by calling `waitIdle` before delete in `internal/server/restore_test.go` (`go test -count=5 -race -run TestRestoreDump_DB10 ./internal/server`: `ok 4.155s`).
- **`ADMIN_INITIAL_PASSWORD` removed & redeployed (`r8`):** `tmp/evidence/M17/logs/m17b-d-remove-pw-r8.log` — `r8` `active`, `ADMIN_INITIAL_PASSWORD present after r8: False`. Added rollback env snapshot warning in `ui/src/lib/components/organisms/EnvEditor.svelte` and `docs/SETUP.md` §6.4.1.
- **Throttled browser upload over `https://panel.dermaga.test` (`osrm.tar.gz`, 74.8 MB):** `tmp/evidence/M17/logs/m17b-d-browser-upload.log`
  - CDP `uploadThroughput: 250_000 B/s` (~2 Mbit/s), dropped connection & full page reload after part 1, resumed in browser.
  - Adaptive part size stepped `10 MiB` → `5 MiB` automatically; two `502` responses recovered via `409` offset sync (all remaining `5 MiB` parts returned `200`).
  - Completed with **`server SHA-256 matched: 89582b43a43aa69104e3a769693189a815fe634e3ac74635f431bf65726a06de`**.
- **Reboot proof (`sudo -S reboot` with `tmp/vm-admin-password`, owner-approved):** `tmp/evidence/M17/logs/m17b-d-reboot-proof.log`
  - `boot_before=2026-12-22 06:42:33` → `boot_after=2026-12-22 12:29:01` (~21 s downtime).
  - Traefik measured impact: restarted by reboot (`MainPID` `35923` → `1065`, active at `12:29:09 UTC`, 8 s after boot; `dermaga.service` active at `12:29:07 UTC`).
  - All 6 containers came back automatically (`app-testapp-r4`, `hook-relay`, `db-pgmain`, `app-umimaclean-r8`, `app-osrm-r4`, `traefik`).
  - All 4 volumes intact (`dg-vol-db-pgmain-data`, `dg-vol-osrm-data`, `dg-vol-umimaclean-tiles`, `dg-vol-umimaclean-uploads`).
  - Both job timers active (`payments-remind` next `12:30:00 UTC`, `photos-prune` next `2026-12-23 00:00:00 UTC`).
  - `https://umimaclean.dermaga.test/health/live` → `HTTP 200 {"status":"ok"}`.
  - OSRM route call from `app-umimaclean-r8` → `Ok 2810.6 Jalan Braga`.

## Release `v0.16.0` (on `93626de`)

- **Local `make release` verification:** `tmp/evidence/M17/logs/m17b-d-make-release-93626de.log` — clean tree, `dermaga version v0.15.0-36-g93626de (commit 93626de)`, `checksums.txt` passed for all 4 hashed assets, `CHANGELOG.md` `[0.16.0]` section present (63 lines).
- **CI on `93626de`:** run `51058100927` — `success`.
- **Release workflow (`release.yml`):** run `51060060617` on tag `v0.16.0` (`93626dea506cd69be71068ff6c2eaa78d431346c`), `conclusion: success` (`2026-12-22T12:45:30Z`, elapsed 4m5s).
- **GitHub release:** https://github.com/r3p-dev/dermaga/releases/tag/v0.16.0 (`isDraft: false`, `isPrerelease: false`, release notes filled: `5064` bytes).
- **Attached assets (5):**
  - `checksums.txt` (323 B) — `sha256:8568f08732153c3080263d6469b866cc02858ce4b21733b5dcc195a61abfbdb7`
  - `dermaga-linux-amd64` (15,712,416 B) — `sha256:9a248b1a4fd09839cddd5cb0cc62d1ff3f6f90e82d936d7c4449a4f7b0fe3101`
  - `dermaga-linux-arm64` (14,614,688 B) — `sha256:50e61c196f1812c953b0dd34c1e1b0775735a0cc06704dc17d418b0ba0fc07bb`
  - `install.sh` (59,370 B) — `sha256:58b17e8498da5c998e8ad542543b0196244261b8da900d8dc37e2c16031066be`
  - `LICENSE` (1,108 B) — `sha256:678a09e5ab22d06f15a47c73c194d7283e4952644d8a6c7ee83efa9dc287332b`
