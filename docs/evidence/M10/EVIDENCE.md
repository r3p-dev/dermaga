# Evidence: M10 (0.10.0) — Updating dermaga, migration guide

Commit under review: the M10a local part was run on the working tree before the rc.1 commits; each VM run below names
the release it used (binaries from GitHub). The last one ran on `v0.10.0-rc.6` (`464aa4c`); the owner tagged `v0.10.0` on `69b4dc3`, which adds only this evidence and PLAN/SETUP text to rc.6. Checkpoint: M10 completed, confirmed by the owner 2026-12-03.

## M10 summary (acceptance criteria of `docs/PLAN.md` M10)

| Criterion | Status | Where |
| --- | --- | --- |
| `UPD-1`–`UPD-4`, `SEC-22` (update side), `REL-11` | PASS | acceptance table below; "rc.1 VM run", "rc.3 VM run", "rc.5 VM run", "rc.6 VM run" |
| Update to a new pre-release in the panel under `oha`: zero failed requests | PASS | rc.1 → rc.3: 7501 × 200; rc.4 → rc.5 and rc.5 → rc.6 on the migrated server: 3001 × 200 per app each; no Traefik restart |
| A tampered checksum is refused | PASS | "rc.1 VM run" (test release source) |
| A new version that fails to start is rolled back automatically | PASS | "rc.1 VM run" (binary that exits; binary that migrates then crashes, with its database backup) |
| `MIG-1`: guide using vps-setup.sh's real paths, units and Traefik layout | PASS | `docs/MIGRATING-FROM-VPS-SETUP.md`; DEC-49 (order: bridge cutover, then apps) |
| `MIG-2`: downtime per app measured; rollback path to the label-based setup tested | PASS | "Rehearsal, part 2": one Traefik restart, about 0.14 s per app; moves and clean-up 0 failed; back to vps-setup and forward again; going back for one app 0 failed on rc.5 ("rc.5 VM run"); bridge for a container without middleware labels on rc.6 ("rc.6 VM run") |
| `MIG-3`: rehearsed on `vps-setup` with portfolio and Kapturae | PASS | "M10b spike", "Rehearsal, part 1", "Rehearsal, part 2" |
| Browser tests of the Updates tab on Firefox | decision recorded (owner, 2026-12-03, M11): the Updates tests run on Chromium, no further search | Firefox content-process segfault, see "browser-updates-firefox.log" below; Chromium PASS |

Open for M11: the Firefox crash; `doctor` files ACME renewal errors under "traefik file provider"; `golang.org/x/mod`
bump; release signing (threat model); Traefik's start (a few handshakes get the default certificate or
`unrecognized name` before `acme.json` is loaded, seen in every measured restart) goes with the Traefik item.

## Acceptance criteria

| Criterion (req ID) | Status | Log file | Excerpt (≤20 lines) |
| --- | --- | --- | --- |
| Database backup before a migration: `VACUUM INTO`, includes WAL content, passes `integrity_check`, 0600, newest 3 kept; no migration without it; restore refuses a broken file (owner adjustment) | PASS | `tmp/evidence/M10/logs/backup.log` | see below |
| `UPD-1`, `NFR-8`: release page asked only on "Check for updates"; stable vs pre-release channel; drafts skipped | PASS | `tmp/evidence/M10/logs/update-unit.log` | see below |
| `UPD-2`, `SEC-22`: tampered binary, missing checksum line and a staged file changed after download are refused, nothing written | PASS | `tmp/evidence/M10/logs/update-unit.log` | see below |
| `UPD-3`: new version that exits, or that systemd restarts within 15 s, is restored; database backup restored only if the new version migrated; restore failure reported | PASS | `tmp/evidence/M10/logs/update-unit.log` | see below |
| `dermaga update rollback` restores the matching database backup when the older binary would refuse the newer schema (owner adjustment); second run goes forward | PASS | `tmp/evidence/M10/logs/update-unit.log` | see below |
| Update state machine: every transition allowed or refused as in ARCHITECTURE §6.4 | PASS | `tmp/evidence/M10/logs/update-unit.log` | `TestTransitionsUPD2` |
| API: `/api/health` public, `/api/updates*` need a session, 409 refusals, 502 when the release page fails (`NFR-4`), `update_started` audited; `Engine.Busy`; `doctor` warns for the test release source | PASS | `tmp/evidence/M10/logs/api.log` | see below |
| `UPD-4`: installer re-run hands the verified binary to the installed update job; failure reported; 0.9.0 keeps replace + restart | PASS | `tmp/evidence/M10/logs/installer.log` | see below |
| Release notes = the version's CHANGELOG section; a version without one gives empty notes (tag build refuses) | PASS | `tmp/evidence/M10/logs/release-notes.log` | see below |
| Negative controls: 11 mutations, each must turn a named test red | PASS | `tmp/evidence/M10/logs/negative-mutations.log` | see below |
| Browser (Chromium): Updates tab journeys, axe AA at 1280/375, light/dark, no horizontal overflow | PASS | `tmp/evidence/M10/logs/browser-updates-chromium.log` | see below |
| Browser fix red first: "is the newest version" shown after an update although no check ran for the new version | PASS (red before the fix) | `tmp/evidence/M10/logs/stale-newest-red.log` | see below |
| Browser (Firefox, the project's configured browser): same tests | decision recorded (was FAIL; owner 2026-12-03: Chromium for these tests, with this evidence as the reason) | `tmp/evidence/M10/logs/browser-updates-firefox.log` | see below; Firefox content process segfault |
| `make check` (no deprecation warnings) | PASS | `tmp/evidence/M10/logs/make-check.log` | see below |
| VM: upgrade, tampered checksum, failing binary restored, migrate-then-crash restored, manual rollback | see "rc.1 VM run" | — | — |
| `dermaga update rollback` to 0.9.0 after the fix | see "rc.3 VM run" | — | — |
| Update job outside the service; backup naming rule | decision recorded | — | DEC-47 |
| Release source, channel, trust, test override, notes from CHANGELOG | decision recorded | — | DEC-48 |

### backup.log

```text
--- PASS: TestBackupBeforeMigrationUPD2 (0.02s)
--- PASS: TestNoBackupWithoutPendingMigration (0.01s)
--- PASS: TestBackupFailureRefusesMigration (0.01s)
--- PASS: TestBackupRetentionKeepsThree (0.06s)
--- PASS: TestRestoreBackupReplacesDatabase (0.02s)
--- PASS: TestRestoreBackupRefusesBrokenFile (0.02s)
--- PASS: TestStoreMigrations_NewerDBRefusal (0.00s)
PASS
ok  	dermaga/internal/store	0.145s
```

### update-unit.log (`go test -race`)

```text
--- PASS: TestApplyRefusesChangedStagedFileSEC22 (0.00s)
--- PASS: TestApplyNewVersionThatExitsIsRestoredUPD3 (0.06s)
--- PASS: TestApplyNewVersionThatCrashesAfterStartIsRestoredUPD3 (0.00s)
--- PASS: TestApplyRestoresDatabaseWhenNewVersionMigratedUPD3 (0.03s)
--- PASS: TestApplyKeepsDatabaseWhenNewVersionDidNotMigrate (0.07s)
--- PASS: TestApplyRestoreThatAlsoFailsSaysSo (0.11s)
--- PASS: TestRollbackSwapsBinaryAndRestoresMatchingDatabase (0.02s)
--- PASS: TestRollbackWithoutMigrationKeepsDatabase (0.02s)
--- PASS: TestRollbackPreviousThatDoesNotStartGoesForwardAgain (0.06s)
--- PASS: TestCheckIsTheOnlyCallToTheReleaseSourceNFR8 (0.18s)
--- PASS: TestStartRefusalsChangeNothingUPD2 (0.18s)
--- PASS: TestStartTamperedChecksumRefusedSEC22 (0.20s)
--- PASS: TestTransitionsUPD2 (0.00s)
--- PASS: TestLatestPicksNewerStableForStableServerUPD1 (0.00s)
--- PASS: TestLatestOffersPreReleasesToPreReleaseServer (0.00s)
--- PASS: TestDownloadRefusesTamperedBinarySEC22 (0.00s)
--- PASS: TestDownloadRefusesMissingChecksumSEC22 (0.00s)
PASS
ok  	dermaga/internal/update	2.865s
```

### api.log

```text
--- PASS: TestHealthIsPublicAndReportsVersionUPD3 (0.08s)
--- PASS: TestUpdatesAPI_UPD1_UPD2 (0.07s)
--- PASS: TestUpdatesAPICheckFailureIs502NFR4 (0.05s)
ok  	dermaga/internal/server	0.307s
--- PASS: TestBusyNamesWhatRunsUPD2 (0.00s)
ok  	dermaga/internal/deploy	4.430s
--- PASS: TestDoctorReleaseSourceOverride (0.00s)
ok  	dermaga/internal/doctor	0.005s
```

### installer.log

```text
--- PASS: TestInstallFreshServer (1.84s)
--- PASS: TestInstallNewerReleaseUsesUpdateJobUPD4 (5.25s)
--- PASS: TestInstallRefusesUnverifiedBinary (1.04s)
ok  	dermaga/install	8.132s
```

### release-notes.log

```text
### Added
- **Settings → Updates (`UPD-1`)**: "Check for updates" asks the release page only when clicked (`NFR-8`) and shows the newer version, its release notes, what will happen and the release's own upgrade notes (whether Traefik restarts). A server running a pre-release is offered pre-releases too; a stable server only releases.
--- negative control: a version without a section
non-empty lines for 0.9.9: 0
# Exit: 0
```

### negative-mutations.log

```text
detected: database copied as a file instead of VACUUM INTO (misses the WAL) -> --- FAIL: TestBackupBeforeMigrationUPD2 (0.01s) --- FAIL: TestRestoreBackupReplacesDatabase (0.01s)
detected: migration without a backup -> --- FAIL: TestBackupBeforeMigrationUPD2 (0.01s) --- FAIL: TestBackupFailureRefusesMigration (0.01s)
detected: stale backup at the same schema restored over newer data -> --- FAIL: TestApplyKeepsDatabaseWhenNewVersionDidNotMigrate (0.06s) --- FAIL: TestRollbackWithoutMigrationKeepsDatabase (0.01s)
detected: systemd restarts during the 15 s settle ignored -> --- FAIL: TestApplyNewVersionThatCrashesAfterStartIsRestoredUPD3 (0.00s) --- FAIL: TestApplyRestoresDatabaseWhenNewVersionMigratedUPD3 (0.00s)
detected: staged binary not re-checked by the job -> --- FAIL: TestApplyRefusesChangedStagedFileSEC22 (0.00s)
detected: downloaded binary not compared with checksums.txt -> --- FAIL: TestDownloadRefusesTamperedBinarySEC22 (0.00s)
detected: stable server offered pre-releases -> --- FAIL: TestLatestPicksNewerStableForStableServerUPD1 (0.00s)
detected: update allowed while a deployment runs -> --- FAIL: TestStartRefusalsChangeNothingUPD2 (0.01s)
detected: release page asked twice per check (NFR-8 count) -> --- FAIL: TestCheckIsTheOnlyCallToTheReleaseSourceNFR8 (0.03s)
detected: queued deployment not reported as busy -> --- FAIL: TestBusyNamesWhatRunsUPD2 (0.00s)
detected: installer never uses the update job -> --- FAIL: TestInstallNewerReleaseUsesUpdateJobUPD4 (5.58s)
mutations not detected: 0
```

The first mutation is also the proof for the owner's WAL point: with a plain file copy, the copy does not even contain
`schema_migrations` yet (everything is still in the WAL), and `CheckBackup` refuses it.

### browser-updates-chromium.log / stale-newest-red.log

```text
  ✓  1 [chromium] › e2e/updates.test.ts:63:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › check, release notes, confirm, restart, result; desktop+narrow light+dark (10.1s)
  ✓  2 [chromium] › e2e/updates.test.ts:172:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › refusals, failed check and a restored update are shown (2.1s)
  2 passed (13.3s)
```

Red before the fix (`stale-newest-red.log`, same test without `checked = false`):

```text
    Locator:  getByText('is the newest version')
    Expected: 0
    Received: 1
```

### browser-updates-firefox.log (FAIL)

```text
  ✘  1 [firefox] › e2e/updates.test.ts:63:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › check, release notes, confirm, restart, result; desktop+narrow light+dark (6.1s)
  ✓  2 [firefox] › e2e/updates.test.ts:171:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › refusals, failed check and a restored update are shown (4.4s)
  ✘  3 [firefox] › e2e/updates.test.ts:63:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › check, release notes, confirm, restart, result; desktop+narrow light+dark (6.3s)
  ✘  4 [firefox] › e2e/updates.test.ts:171:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › refusals, failed check and a restored update are shown (3.5s)
  ✘  5 [firefox] › e2e/updates.test.ts:63:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › check, release notes, confirm, restart, result; desktop+narrow light+dark (2.9s)
  ✘  6 [firefox] › e2e/updates.test.ts:171:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › refusals, failed check and a restored update are shown (3.3s)
    Error: frame.evaluate: Page crashed
  5 failed
```

What is known (probes in the scratchpad, not committed): Firefox's content process exits on **signal 11** (Playwright
`DEBUG=pw:browser`, scratchpad probe: `WARNING: process 259299 exited on signal 11`), always inside `page.evaluate` (axe or `settleTransitions`) shortly
after the Updates tab renders. Chromium passes the same file every time. The rate varies (1/5 against the real daemon,
up to 5/8 with the mocked API); a probe with the tab reduced to one static heading still crashed 1/8, while the Health tab
passed 16/16 with the same probe. Not the cause (each tested): the dialog, the release-notes card, the `<pre>`, the
`grid-cols-[auto_1fr]` list, the skeleton, the polling `$effect`, request interception, the viewport, waiting for
network idle. The full Firefox suite on clean `v0.9.0` passed 18/18 in the same session; with these changes and
`--workers=2` it passed 19/20, the one failure being this crash. CI does not run browser tests. Open question for the
owner.

### make-check.log

```text
ok   ui
ok   lint
ok   test
ok   vulncheck
ok   build-all
ok   policy
ok   shellcheck
=== make check passed successfully ===
# Exit: 0
```

## Run & view

Locally: `make build && cd ui && bunx playwright test e2e/updates.test.ts` (Firefox; see the FAIL above), or run the
panel the way the browser tests do: `make build`, then
`mkdir -p /tmp/dermaga-e2e/{data,config,run}; export XDG_DATA_HOME=/tmp/dermaga-e2e/data XDG_CONFIG_HOME=/tmp/dermaga-e2e/config XDG_RUNTIME_DIR=/tmp/dermaga-e2e/run; echo correct-password-123 | bin/dermaga admin set-password; bin/dermaga daemon`
and open `http://127.0.0.1:7070/settings?tab=updates`. On a `dev` build "Check for updates"
answers "this dermaga is a development build; updates are for release builds" (no request is made). On `dermaga-vm`
after the rc.1 tag: `ssh dermaga`, `http://127.0.0.1:7070/settings?tab=updates`.

## Screens

Captured with `EVIDENCE_MILESTONE=M10` in Chromium (mocked update API); each opened before PASS.

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M10/screenshots/updates-available-1280-light.png` | Settings → Updates | 1280 | light | Layout B: left card running rc.1, available rc.2 with pre-release badge, "What will happen", the release's upgrade notes, Update button, empty Last update; right card release notes with View on GitHub |
| `tmp/evidence/M10/screenshots/updates-confirm-1280-dark.png` | Settings → Updates, confirm dialog | 1280 | dark | "Update dermaga to v0.10.0-rc.2?" with the three consequences, Cancel focused, Update button |
| `tmp/evidence/M10/screenshots/updates-done-375-dark.png` | Settings → Updates after the update | 375 | dark | Cards stacked; running rc.2, not checked yet (no stale "newest version" line), Last update "Updated: rc.1 → rc.2" with time and audit log link |
| `tmp/evidence/M10/screenshots/updates-restored-refused-375-light.png` | Settings → Updates | 375 | light | Refusal "A deployment is queued. Update when it has finished.", Last update "Did not start; previous version restored" with reason and the database-restored note, release notes card below |

## How it works

```mermaid
sequenceDiagram
  participant UI as Settings → Updates
  participant API as /api/updates*
  participant M as update.Manager (daemon)
  participant GH as GitHub releases
  participant J as dermaga update apply (dermaga-update.service)
  participant S as dermaga.service
  UI->>API: POST /check (click only)
  API->>M: Check → Source.Latest
  M->>GH: GET /repos/r3p-dev/dermaga/releases
  UI->>API: POST /apply {tag}
  API->>M: Start (Busy? disk? job running?) → 202
  M->>GH: checksums.txt + dermaga-linux-<arch>, SHA-256 compared
  M->>M: write dermaga.new, audit update_started
  M->>J: systemd-run --user --unit=dermaga-update.service
  J->>J: re-check SHA-256, keep dermaga.previous, rename new into place
  J->>S: systemctl --user restart (old daemon exits)
  S->>S: store.Open: VACUUM INTO dermaga.db.before-<new> before migrating
  J->>S: GET /api/health until version = new (60 s), NRestarts stable 15 s
  alt fails
    J->>S: stop, previous binary back, DB backup back if newer schema, start, prove old version
  end
  J->>J: update-result.json
  UI->>API: GET /updates (polls through the restart)
  API->>M: ImportResult → settings + audit update_<outcome>
```

## Code tour

1. `internal/store/backup.go`: `backupBeforeMigration` (`VACUUM INTO`, check, rename, prune), `CheckBackup`, `RestoreBackup`, `SchemaVersion`; called from `store.go` `migrate` before a pending migration.
2. `internal/update/release.go`: `Source.Latest` (channel rule), `Source.Download` (SHA-256 against `checksums.txt`), `UpgradeNotes`, `ValidateReleasesURL`.
3. `internal/update/job.go`: `Job.Apply`, `waitServing` (health + `NRestarts`), `restore`, `restoreDatabase` (the schema rule), `Rollback`.
4. `internal/update/manager.go`: states and `move` (the only place they change), `Check`, `Start`, `run` (download, verify, `systemd-run`), `ImportResult`, `Status`.
5. `internal/deploy/switch.go` `Engine.Busy`; `internal/server/updates.go` (routes, types); `internal/doctor/doctor.go` `releaseSourceOverride`.
6. `cmd/dermaga/main.go`: `store.BinaryVersion`, `newUpdateManager`, `runUpdate` (`update apply`, `update rollback`).
7. `ui/src/lib/components/UpdatesSettings.svelte` (layout B) and `ui/e2e/updates.test.ts`.
8. `install/install.sh`: `has_update_job`, `update_with_job`; `Makefile` `release` (notes) and `.github/workflows/release.yml` (`--notes-file`).

## Decisions & deviations

- DEC-47, DEC-48 (ARCHITECTURE §7); flow §5.9; state machine §6.4 rewritten to what is built (the earlier table had a
  separate `verifying` state; download and check are one step here).
- Owner adjustments applied: database copy by `VACUUM INTO`, proven to open and pass `integrity_check`; rollback restores
  the matching database backup.
- `golang.org/x/mod` moved from indirect to direct at v0.42.0 (v0.43.0 exists; kept because the tools require v0.42.0).
- CHANGELOG now has a section per release candidate (`[0.10.0-rc.1]`), because the panel shows the section of the exact
  version found and a tag build refuses a version without one.
- Nothing done as root. No change to Traefik's static config, unit or image (`git diff v0.9.0` on `internal/quadlet`,
  `internal/traefik`, `internal/reconciler` is empty).

## rc.1 VM run (2026-12-02, `v0.10.0-rc.1` = `1e2a440`)

Release binaries were downloaded with `gh release download` and checked with `sha256sum -c` against the release's
`checksums.txt` before use. The VM was on `v0.9.0-rc.3` and was first brought to `v0.9.0` the same way
(`vm-baseline-v090.log`: 6001 × 200, Traefik restarted: no). Test fixtures (not releases, never published): a static
program that exits 1 at start, and rc.1 built in a throwaway clone with one extra migration (`0008_m10_fixture.sql`)
and an exit 8 s after start, stamped `v0.10.0-rc.92` so it can answer as a newer version. The panel was driven in
Chromium through the SSH tunnel (Firefox crashes on this tab, below).

| Criterion (req ID) | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| Release workflow for the tag succeeded; release body = CHANGELOG `[0.10.0-rc.1]` (plus the Install block `release.yml` appends) | PASS | `tmp/evidence/M10/logs/rc1-release-body.log` | see below |
| `REL-11`: upgrade `v0.9.0` → rc.1 by binary replacement under `oha` 50 req/s | PASS, **no Traefik restart** | `tmp/evidence/M10/logs/vm-upgrade-v090-rc1.log` | see below |
| `NFR-8`: no request to the release source until "Check for updates" is clicked; negative control: a direct request is counted | PASS | `tmp/evidence/M10/logs/vm-nfr8.log` | see below |
| `SEC-22`: tampered checksum refused in the panel, binary SHA-256 unchanged, nothing written, no restart | PASS | `tmp/evidence/M10/logs/vm-tampered.log` | see below |
| `UPD-3`: a binary that exits at start is restored automatically and shown in the panel | PASS | `tmp/evidence/M10/logs/vm-exits.log` | see below |
| `UPD-3`: a binary that migrates and then crashes is restored with its database backup | PASS | `tmp/evidence/M10/logs/vm-migcrash.log` | see below |
| Manual rollback rc.1 → `v0.9.0` and forward under `oha` (binary replacement, SETUP §6.3) | PASS, no Traefik restart | `tmp/evidence/M10/logs/vm-rollback-replace-rc1-v090.log`, `vm-forward-v090-rc1.log` | see below |
| `dermaga update rollback` rc.1 → `v0.9.0` | **FAIL** (finding 1, fixed locally for rc.2) | `tmp/evidence/M10/logs/vm-rollback-cli-to-v090.log` | see below |
| Long SHA-256 values in a refusal stay inside the card | **FAIL** (finding 2, fixed locally for rc.2) | `tmp/evidence/M10/screenshots/vm-tampered-result-1280-light.png` | screenshot |
| `DERMAGA_RELEASES_URL` drop-in removed; `doctor` release-source check back to OK (negative control: it warned before) | PASS | `tmp/evidence/M10/logs/vm-release-source-down.log` | see below |
| Reboot via SETUP §3.2 (`sudo -S reboot` over SSH): dermaga, Traefik, testapp back | PASS | `tmp/evidence/M10/logs/vm-reboot.log` | see below |
| Demo state and invariants (`seed.sh`) | PASS | `tmp/evidence/M10/logs/vm-seed.log` | see below |
| Denied logins, last | PASS | `tmp/evidence/M10/logs/vm-denied-logins.log` | see below |
| Firefox crash, time-boxed (owner): Playwright 1.65.2 locally and the official image `mcr.microsoft.com/playwright:v1.65.2-noble@sha256:3f936b2fe433744e8e63bb238a2659b9eb1fdd201d7aa65e4c43f2a84726f97c` | **FAIL** (open, M11) | `tmp/evidence/M10/logs/firefox-pw-1.65.2.log`, `firefox-official-image.log` | see below |
| Updates browser tests on Chromium (owner decision), whole suite | PASS | `tmp/evidence/M10/logs/browser-suite-split.log`, `sha-overflow-green.log` | see below |

### rc1-release-body.log

```text
run: v0.10.0-rc.1 success 1e2a440
prerelease=true assets=checksums.txt,dermaga-linux-amd64,dermaga-linux-arm64,install.sh,LICENSE
only difference above: the Install block release.yml appends
```

### vm-upgrade-v090-rc1.log

```text
=== before
dermaga version v0.9.0 (commit 1fc726d)
=== replace 18:38:46 (old binary kept as dermaga.previous, SETUP §6.3)
.local/bin/dermaga.new: OK
=== after
dermaga version v0.10.0-rc.1 (commit 1e2a440)
no database backup (no migration pending)
Traefik restarted: no
status codes: {"200":6001}
RESULT upgrade-v090-rc1: oha non-2xx=0 connection-errors=0
```

### vm-nfr8.log

```text
=== negative control: a request made on the VM is counted
direct GET /releases -> 200
GET /releases since up: 1
=== reset the counter (up again: no restart when nothing changed)
GET /releases since up: 0
=== fresh daemon (no check held in memory)
=== Updates tab open for 10 s, no click
GET /releases since up: 0
=== click Check for updates
GET /releases since up: 1
RESULT nfr8: 0 requests before the click, 1 after
```

### vm-tampered.log

```text
published v0.10.0-rc.90 (binary sha256 5631e88363c0e8649b66850db4352f31920b9c20d9b1bd7c9e3d50f708ef3bff, checksums.txt says 4a763b886501bdff557e1605392c784a6829dea1a6618acb67cab7e8e490c540)
binary sha256 before: 5631e88363c0e8649b66850db4352f31920b9c20d9b1bd7c9e3d50f708ef3bff
binary sha256 after:  5631e88363c0e8649b66850db4352f31920b9c20d9b1bd7c9e3d50f708ef3bff
running: dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga.service: active, NRestarts=0
audit: update_refused - Update to v0.10.0-rc.90 refused: checksum not verified: dermaga-linux-amd64 of v0.10.0-rc.90 has SHA-256 5631e88363c0e8649b66850db4352f31920b9c20d9b1bd7c9e3d50f
no dermaga.new left
RESULT tampered: refused, binary unchanged
```

The tampered asset was the rc.1 binary itself (only its `checksums.txt` line was wrong), so equal hashes alone prove
little; that nothing was written (no `dermaga.new`) and the daemon was not restarted (`NRestarts=0`) shows nothing changed.

### vm-exits.log

```text
published v0.10.0-rc.91 (binary sha256 5230207041ebcb2ae271efbdda2cd1c50b82560dbadff6bf105c358ec01fa841, checksums.txt says 5230207041ebcb2ae271efbdda2cd1c50b82560dbadff6bf105c358ec01fa841)
binary sha256 before: 5631e88363c0e8649b66850db4352f31920b9c20d9b1bd7c9e3d50f708ef3bff
UI finished after 79 s: Updates | Running | v0.10.0-rc.1 | Available | Not checked yet | Checked | never since dermaga started | Check for updates | Last update | Did not start; previous version restored: v0.10.0-rc.1 → v0.10.0-rc.91 · 2 Dec 2026, 18:49 | Reason: v0.10.0-rc.91 did not answer within 1m0s | View in the audit log
binary sha256 after:  5631e88363c0e8649b66850db4352f31920b9c20d9b1bd7c9e3d50f708ef3bff
running: dermaga version v0.10.0-rc.1 (commit 1e2a440)
update.last_result: {"outcome":"restored","from":"v0.10.0-rc.1","to":"v0.10.0-rc.91","reason":"v0.10.0-rc.91 did not answer within 1m0s","finished_at":"2026-12-02T11:49:30.679936319Z"}
audit: update_restored - dermaga v0.10.0-rc.91 did not start; v0.10.0-rc.1 was restored: v0.10.0-rc.91 did not answer within 1m0s
v0.10.0-rc.91 did not answer within 1m0s; restoring v0.10.0-rc.1
restored: v0.10.0-rc.91 did not answer within 1m0s
RESULT exits: restored to v0.10.0-rc.1 automatically
```

### vm-migcrash.log

```text
=== after
running: dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga.service: active, NRestarts=0
dermaga.db.before-v0.10.0-rc.92
db schema: 7 | m10_fixture table: False
update.last_result: {"outcome":"restored","from":"v0.10.0-rc.1","to":"v0.10.0-rc.92","reason":"v0.10.0-rc.92 started but systemd restarted it within 15s","database_restored":true,"finished_at":"2026-12-02T11:51:15.747712924Z"}
v0.10.0-rc.92 started but systemd restarted it within 15s; restoring v0.10.0-rc.1
Restoring the database from /home/server/.local/share/dermaga/dermaga.db.before-v0.10.0-rc.92 (schema 8 → 7); changes made since the update are lost
dermaga.db.before-v0.10.0-rc.92 integrity: ok schema: 7
RESULT migcrash: restored to v0.10.0-rc.1 with its database backup
```

### vm-rollback-replace-rc1-v090.log

```text
dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga version v0.9.0 (commit 1fc726d)
Traefik restarted: no
status codes: {"200":6001}
RESULT rollback-rc1-v090: oha non-2xx=0 connection-errors=0
```

### vm-forward-v090-rc1.log

```text
dermaga version v0.9.0 (commit 1fc726d)
dermaga version v0.10.0-rc.1 (commit 1e2a440)
Traefik restarted: no
status codes: {"200":6001}
RESULT forward-v090-rc1: oha non-2xx=0 connection-errors=0
```

### vm-rollback-cli-to-v090.log

```text
dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga version v0.9.0 (commit 1fc726d)
dermaga v0.10.0-rc.1: going back to the previous version kept at /home/server/.local/bin/dermaga.previous
Stopping dermaga.service and putting the previous version back
dermaga did not answer within 1m0s; starting v0.10.0-rc.1 again
restored: the previous version did not start: dermaga did not answer within 1m0s
Traefik restarted: no
status codes: {"200":7501}
```

Finding 1: v0.9.0 has no `/api/health` (its panel answers 404 for unknown `/api/` paths), so the job never saw it
answer, judged it "did not start" after 60 s and went forward to rc.1 again (apps served 7501 × 200 throughout).
Fixed locally: `update.PanelHealth` counts a 404 from the panel as an older dermaga answering, and `Rollback` takes the
version from `dermaga version` (`TestPanelHealthOlderDaemonWithoutHealthEndpoint`,
`TestRollbackToVersionWithoutHealthEndpointNamesIt`; red before the fix: `undefined: PanelHealth`). Not provable on
the VM before rc.2 (VM binaries come from tags). A first attempt was refused as designed ("the previous version is
the same binary as the current one"): the restored panel updates had kept rc.1 as `dermaga.previous`; SETUP now says so.

Finding 2: the refusal message overflowed the card by 168 px. Fixed with `wrap-anywhere` on the three lines that show
server text; `sha-overflow-red.log` (red: `alert overflows its box by 168px at 1280`) and `sha-overflow-green.log`.

### vm-release-source-down.log

```text
[WARN] release source Update checks use the test release source http://127.0.0.1:8089/releases
drop-in removed, dermaga restarted
release source down; left: 0 files
[OK  ] release source Update checks use the dermaga release page
DERMAGA_DNS_RESOLVER=127.0.0.1:8053
inactive
```

The other `doctor` items after `down` are not from M10: the DNS resolver warning is the M8 test drop-in (kept on
purpose); `domains dns` fails because the `doctor` CLI asks the system resolver, not the test DNS (same in the M9 run);
the `network-online` and TOTP warnings are known. After the reboot, `seed.sh`'s `doctor` also lists a Traefik ACME
renewal error for `expiring.dermaga.test` (the 5-minute M8 test certificate, whose DNS record is gone) under
"traefik file provider": open question.

### vm-reboot.log

```text
Boot time before: 2026-12-02 11:33:18
Boot time after: 2026-12-02 12:06:04
active
dermaga version v0.10.0-rc.1 (commit 1e2a440)
testapp HTTP code after reboot: 200
PASS: SETUP §3.2 reboot succeeded; dermaga, Traefik, and testapp returned without intervention
```

### vm-seed.log

```text
PASS: M7 invariants hold
PASS: dermaga daemon, Traefik, Pebble, test DNS and panel ready
=== Dermaga M8 Demo State Ready ===
```

### vm-denied-logins.log

```text
PASS  firewall rules open only ssh, 80, 443/tcp, 443/udp
PASS  old port 22 closed
PASS  panel port 7070 closed from outside (SEC-2)
PASS  password login not offered to server
PASS  root refused, even with the key
PASS  provider user debian refused, even with the key
PASS  a new login works again after the VM-side unban (2026-12-02T19:12:21+07:00)
PASS  fail2ban banned the workstation during the denied logins (bans 15 -> 16)
all checks passed
```

### firefox-pw-1.65.2.log

```text
Version 1.65.2
    Error: frame.evaluate: Page crashed
  4 failed
  2 passed (37.9s)
```

### firefox-official-image.log

```text
    Error: frame.evaluate: Page crashed
  6 failed
```

Playwright 1.65.2 brings the same Firefox build (`firefox-1572`). This host is not a Playwright-supported OS (it uses
the Ubuntu 24.04 fallback build), but the crash happens the same way in Microsoft's Ubuntu 24.04 image, so the OS is
not the cause. The bump was reverted (owner: try only). Owner decision: the Updates tests run on Chromium
(`ui/playwright.config.ts`, project `chromium`, `testMatch: 'updates.test.ts'`); the crash stays an open FAIL for M11.

### browser-suite-split.log

```text
  ✓  18 [chromium] › e2e/updates.test.ts:63:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › check, release notes, confirm, restart, result; desktop+narrow light+dark (9.9s)
  ✓  20 [chromium] › e2e/updates.test.ts:172:2 › Settings -> Updates (UPD-1, UPD-2, UPD-3) › refusals, failed check and a restored update are shown (2.0s)
  20 passed (1.4m)
```

### Screens (VM, Chromium through the SSH tunnel)

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M10/screenshots/vm-nfr8-checked-1280-light.png` | Settings → Updates | 1280 | light | Running rc.1, available `v0.10.0-rc.90` (test source) with the test release notes |
| `tmp/evidence/M10/screenshots/vm-tampered-result-1280-light.png` | Settings → Updates | 1280 | light | Red refusal naming both SHA-256 values and "Nothing was changed"; the hashes run past the card's right edge (finding 2) |
| `tmp/evidence/M10/screenshots/vm-exits-result-375-dark.png` | Settings → Updates | 375 | dark | Running rc.1; Last update "Did not start; previous version restored: rc.1 → rc.91", reason "did not answer within 1m0s" |
| `tmp/evidence/M10/screenshots/vm-migcrash-result-1280-light.png` | Settings → Updates | 1280 | light | Running rc.1; Last update restored rc.92, reason "started but systemd restarted it within 15s", database restored note |

## rc.2 (2026-12-02, tag `v0.10.0-rc.2` = `83cabc0`): not released, fixes for rc.3

| Criterion | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| Release workflow for the tag and release notes | **FAIL**: the run failed in `make check` (`TestUpdatesAPI_UPD1_UPD2`), no release exists; CI on `main` for the same commit was green | `tmp/evidence/M10/logs/rc2-release-body.log` | see below |
| Cause reproduced before the fix: `update_started` written after the state says restarting | PASS (red: 145 of 300 runs fail with `-race -cpu 1,2`) | `tmp/evidence/M10/logs/audit-race-red.log` | see below |
| After the fix (entry written first) | PASS (0 of 300) | `tmp/evidence/M10/logs/audit-race-green.log` | see below |
| Owner rule: a 404 counts only for a rollback target older than `v0.10.0-rc.1`; rc.2 was broader (any target) | PASS (red before the fix) | `tmp/evidence/M10/logs/rollback-404-scope-red.log`, `rollback-404-scope-green.log` | see below |
| Negative controls, 14 mutations (3 new: the cut-off, "any target may answer 404", never reaching restarting) | PASS | `tmp/evidence/M10/logs/negative-mutations-rc3.log` | see below |
| rc.2 VM run (panel update, `update rollback`, installer, long messages, upgrade notes, reboot, demo state, denied logins) | ran on rc.3 instead | — | see "rc.3 VM run" |

Both `audit-race-*.log` and `rc2-release-body.log` print PASS from `evidence-run` because their commands end in a
pipe or an `echo`; the excerpts are what counts.

### rc2-release-body.log

```text
run: v0.10.0-rc.2 failure 83cabc0
ci: main success 83cabc0
release not found
release not found
```

### audit-race-red.log / audit-race-green.log

```text
      1 FAIL	dermaga/internal/server	121.676s
    145     updates_test.go:114: update_started missing from the audit log
--- after the fix
      1 ok  	dermaga/internal/server	126.336s
```

### rollback-404-scope-red.log

```text
    job_test.go:372: a 0.10.0+ target answering 404 must not count as rolled back: {Outcome:rolled_back From:v0.10.0 To:v0.10.0-rc.1 Reason: DatabaseRestored:false FinishedAt:2026-12-03 10:00:00 +0000 UTC}
--- FAIL: TestRollbackTo010TargetAnswering404GoesForward (0.00s)
    job_test.go:384: unknown target version answering 404 must not count: {Outcome:rolled_back From:v0.10.0 To: Reason: DatabaseRestored:false FinishedAt:2026-12-03 10:00:00 +0000 UTC}
--- FAIL: TestRollbackTargetWithUnreadableVersionNeeds200 (0.00s)
--- PASS: TestApplyRestoreTargetAnswering404IsFailure (0.11s)
```

### negative-mutations-rc3.log (new lines)

```text
detected: rc.1 treated as older than /api/health -> --- FAIL: TestRollbackTo010TargetAnswering404GoesForward (0.00s) --- FAIL: TestPredatesHealthBoundary (0.00s) 
detected: any rollback target may answer 404 -> --- FAIL: TestRollbackTo010TargetAnswering404GoesForward (0.00s) --- FAIL: TestRollbackTargetWithUnreadableVersionNeeds200 (0.00s) 
detected: never reaches restarting -> --- FAIL: TestStartDownloadsVerifiesAndLaunchesJobUPD2 (5.01s) 
mutations not detected: 0
```

## rc.3 VM run (2026-12-03, `v0.10.0-rc.3` = `610a8b4`)

Release binaries from GitHub, checked with `sha256sum -c` against the release's `checksums.txt`. The 404-rule fixture
(not a release) is the `v0.9.0` source built in a throwaway clone with `-X main.Version=v0.10.0-rc.93`: 0.9.0 code
without `/api/health` that reports a version which must have it. The panel was driven in Chromium through the SSH tunnel.

| Criterion (req ID) | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| Release workflow for rc.3; notes = CHANGELOG `[0.10.0-rc.3]` (plus the Install block) | PASS | `tmp/evidence/M10/logs/rc3-release-body.log` | see below |
| Race stress `go test -race -count=50 -cpu 1,2,4`: `internal/update` | PASS | `tmp/evidence/M10/logs/race-stress-rc3.log` | see below |
| Same on `internal/server`, whole package | did not finish: Go's default 10 min test timeout (the running test had run 0 s: total time, not a hang) | `tmp/evidence/M10/logs/race-stress-rc3.log` | see below |
| Same on the update routes of `internal/server` (`TestUpdatesAPI*`, `TestHealthIsPublic*`), 60 min timeout | PASS (450 passes, no data race) | `tmp/evidence/M10/logs/race-stress-rc3-server-updates.log` | see below |
| `UPD-1`–`UPD-2`, `REL-11`: panel update rc.1 → rc.3 from the GitHub release under `oha` 50 req/s | PASS, **no Traefik restart** | `tmp/evidence/M10/logs/vm-panel-update-rc1-rc3.log` | see below |
| Installed binary = the release's SHA-256 | PASS | `tmp/evidence/M10/logs/vm-rc3-binary-sha.log` | `c6d8499b9c719fe3d7c2264dfd919e88b983382814aa6d8d918f7a3e37e0b8ad` both |
| `dermaga update rollback` rc.3 → rc.1, then forward again (second rollback) under `oha` | PASS, no Traefik restart | `tmp/evidence/M10/logs/vm-rollback-rc3-rc1.log`, `vm-forward-rc1-rc3.log` | see below |
| `dermaga update rollback` rc.3 → `v0.9.0` (rc.1 finding 1) under `oha`; forward by binary replacement | PASS, no Traefik restart | `tmp/evidence/M10/logs/vm-rollback-rc3-v090.log`, `vm-forward-v090-rc3.log` | see below |
| Owner's 404 rule on the VM: a target reporting 0.10.0+ that answers only 404 is not accepted, rc.3 runs again | PASS | `tmp/evidence/M10/logs/vm-rollback-404-rule.log` | see below |
| `UPD-4`: installer of rc.3 over rc.1 under `oha`, through the update job | PASS, no Traefik restart | `tmp/evidence/M10/logs/vm-installer-rc3-over-rc1.log` | see below |
| Installer re-run changes nothing (same dermaga start time, same Traefik invocation) | PASS | `tmp/evidence/M10/logs/vm-installer-rc3-rerun.log` | see below |
| Long refusal message wraps on the VM (rc.1 finding 2); test source removed, `doctor` release source OK (warned before) | PASS | `tmp/evidence/M10/logs/vm-wrap-rc3.log` | see below |
| Reboot via SETUP §3.2; demo state and invariants; denied logins last | PASS | `tmp/evidence/M10/logs/vm-reboot-rc3.log`, `vm-seed-rc3.log`, `vm-denied-logins-rc3.log` | see below |

### rc3-release-body.log

```text
run: v0.10.0-rc.3 success 610a8b4
prerelease=true assets=checksums.txt,dermaga-linux-amd64,dermaga-linux-arm64,install.sh,LICENSE
notes = CHANGELOG [0.10.0-rc.3] section
    curl -fsSL https://github.com/r3p-dev/dermaga/releases/download/v0.10.0-rc.3/install.sh | sudo bash
```

### race-stress-rc3.log

```text
ok  	dermaga/internal/update	304.675s
panic: test timed out after 10m0s
	running tests:
		TestDefaultsAPI_APP11 (0s)
FAIL	dermaga/internal/server	600.075s
```

### race-stress-rc3-server-updates.log

```text
ok  	dermaga/internal/server	169.270s
(450 lines "--- PASS", 0 "--- FAIL", 0 "DATA RACE")
```

### vm-panel-update-rc1-rc3.log

```text
=== before
dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga version v0.9.0 (commit 1fc726d)
=== click Check for updates, then Update 20:38:42
=== after
dermaga version v0.10.0-rc.3 (commit 610a8b4)
dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga v0.10.0-rc.3 is running.
update.last_result: {"outcome":"updated","from":"v0.10.0-rc.1","to":"v0.10.0-rc.3","finished_at":"2026-12-02T13:39:14.050274465Z"}
audit: update_updated - dermaga updated from v0.10.0-rc.1 to v0.10.0-rc.3
audit: update_started - dermaga update from v0.10.0-rc.1 to v0.10.0-rc.3 started (SHA-256 c6d8499b9c719fe3d7c2264dfd919e88b983382814aa6d8d918f7a3e37e0b8ad verified)
Traefik restarted: no
status codes: {"200":7501}
RESULT panel-rc1-rc3: oha non-2xx=0 connection-errors=0
```

### vm-rollback-rc3-rc1.log

```text
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
previous: dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga v0.10.0-rc.1 is running again.
exit=0
running:  dermaga version v0.10.0-rc.1 (commit 1e2a440)
previous: dermaga version v0.10.0-rc.3 (commit 610a8b4)
Traefik restarted: no
status codes: {"200":7501}
RESULT rollback-rc3-rc1: running v0.10.0-rc.1 (expected v0.10.0-rc.1), oha non-2xx=0 connection-errors=0
```

### vm-forward-rc1-rc3.log

```text
running:  dermaga version v0.10.0-rc.1 (commit 1e2a440)
previous: dermaga version v0.10.0-rc.3 (commit 610a8b4)
dermaga v0.10.0-rc.3 is running again.
exit=0
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
previous: dermaga version v0.10.0-rc.1 (commit 1e2a440)
Traefik restarted: no
status codes: {"200":7501}
RESULT forward-rc1-rc3: running v0.10.0-rc.3 (expected v0.10.0-rc.3), oha non-2xx=0 connection-errors=0
```

### vm-rollback-rc3-v090.log

```text
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
previous: dermaga version v0.9.0 (commit 1fc726d)
dermaga v0.9.0 is running again.
exit=0
running:  dermaga version v0.9.0 (commit 1fc726d)
previous: dermaga version v0.10.0-rc.3 (commit 610a8b4)
Traefik restarted: no
status codes: {"200":7501}
RESULT rollback-rc3-v090: running v0.9.0 (expected v0.9.0), oha non-2xx=0 connection-errors=0
```

### vm-rollback-404-rule.log

```text
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
previous: dermaga version v0.10.0-rc.93 (commit fixture-v0.9.0-code)
v0.10.0-rc.93 answered without /api/health (404) within 1m0s; starting v0.10.0-rc.3 again
restored: the previous version did not start: v0.10.0-rc.93 answered without /api/health (404) within 1m0s
exit=1
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
previous: dermaga version v0.10.0-rc.93 (commit fixture-v0.9.0-code)
Traefik restarted: no
status codes: {"200":7501}
RESULT rollback-404-rule: running v0.10.0-rc.3 (expected v0.10.0-rc.3), oha non-2xx=0 connection-errors=0
```

### vm-forward-v090-rc3.log

```text
dermaga version v0.9.0 (commit 1fc726d)
dermaga version v0.10.0-rc.3 (commit 610a8b4)
Traefik restarted: no
status codes: {"200":6001}
RESULT forward-v090-rc3: oha non-2xx=0 connection-errors=0
```

### vm-installer-rc3-over-rc1.log

```text
running:  dermaga version v0.10.0-rc.1 (commit 1e2a440)
dermaga.service started: Wed 2026-12-02 20:35:42 UTC
traefik InvocationID: e285e427ea2d417585b8a5504f2f3ae0
  ✓ verified /home/server/.local/bin/dermaga.new (sha256 c6d8499b9c719fe3d7c2264dfd919e88b983382814aa6d8d918f7a3e37e0b8ad); dermaga installs it and restores the current version if it does not start
Replacing dermaga v0.10.0-rc.1 with v0.10.0-rc.3 (previous version kept at /home/server/.local/bin/dermaga.previous)
dermaga v0.10.0-rc.3 is running.
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
dermaga.service started: Wed 2026-12-02 20:38:18 UTC
traefik InvocationID: e285e427ea2d417585b8a5504f2f3ae0
Traefik restarted: no
status codes: {"200":10001}
RESULT installer-rc3-over-rc1: oha non-2xx=0 connection-errors=0
```

### vm-installer-rc3-rerun.log

```text
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
dermaga.service started: Wed 2026-12-02 20:38:18 UTC
traefik InvocationID: e285e427ea2d417585b8a5504f2f3ae0
  ✓ already installed (sha256 c6d8499b9c719fe3d7c2264dfd919e88b983382814aa6d8d918f7a3e37e0b8ad)
  ✓ nothing changed: this server was already set up
running:  dermaga version v0.10.0-rc.3 (commit 610a8b4)
dermaga.service started: Wed 2026-12-02 20:38:18 UTC
traefik InvocationID: e285e427ea2d417585b8a5504f2f3ae0
Traefik restarted: no
status codes: {"200":10001}
RESULT installer-rc3-rerun: oha non-2xx=0 connection-errors=0
```

### vm-wrap-rc3.log

```text
published v0.10.0-rc.90 (binary sha256 c6d8499b9c719fe3d7c2264dfd919e88b983382814aa6d8d918f7a3e37e0b8ad, checksums.txt says 4a763b886501bdff557e1605392c784a6829dea1a6618acb67cab7e8e490c540)
refusal overflow at 1280px: 0
refusal overflow at 375px: 0
[WARN] release source Update checks use the test release source http://127.0.0.1:8089/releases
release source down; left: 0 files
[OK  ] release source Update checks use the dermaga release page
no test files
```

### vm-reboot-rc3.log / vm-seed-rc3.log / vm-denied-logins-rc3.log

```text
Boot time before: 2026-12-02 12:06:03
Boot time after: 2026-12-02 20:45:54
dermaga version v0.10.0-rc.3 (commit 610a8b4)
testapp HTTP code after reboot: 200
PASS: SETUP §3.2 reboot succeeded; dermaga, Traefik, and testapp returned without intervention
PASS: M7 invariants hold
PASS: dermaga daemon, Traefik, Pebble, test DNS and panel ready
PASS  a new login works again after the VM-side unban (2026-12-03T03:48:00+07:00)
PASS  fail2ban banned the workstation during the denied logins (bans 16 -> 17)
all checks passed
```

The `doctor` output inside `seed.sh` lists the same items as in the rc.1 run (ACME renewal error for the M8 test domain
under "traefik file provider", an M11 item; `domains dns` from the CLI's system resolver; DNS-resolver, TOTP and
`network-online` warnings) plus `clock not synchronised` right after the boot, which the M9 run also showed after a boot.

### Screens (VM, Chromium through the SSH tunnel)

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M10/screenshots/vm-panel-rc1-rc3-checked-1280-light.png` | Settings → Updates | 1280 | light | Running rc.1, available `v0.10.0-rc.3` from GitHub with its release notes and upgrade notes |
| `tmp/evidence/M10/screenshots/vm-panel-rc1-rc3-result-375-dark.png` | Settings → Updates | 375 | dark | Running rc.3; Last update "Updated: v0.10.0-rc.1 → v0.10.0-rc.3" |
| `tmp/evidence/M10/screenshots/vm-wrap-rc3-result-375-dark.png` | Settings → Updates | 375 | dark | Refusal with both SHA-256 values wrapped inside the card; Last update "Updated: rc.1 → rc.3" from the installer run |

## M10b spike (2026-12-03, `dermaga-vm` reverted to `vps-setup`, dermaga `v0.10.0-rc.3`)

Starting point: snapshot `vps-setup` (vps-setup.sh 1.2.5, `USER_NAME=server`), cold-started so `on_reboot=restart`
applies. Traefik's `le` resolver was pointed at Pebble before any app had a domain (`test/vm/setup_pebble.sh` now also
handles vps-setup's layout); no request ever went to Let's Encrypt. portfolio (`ghcr.io/r3p-dev/portfolio:latest`)
and Kapturae were deployed with `vps deploy` from copies of their `compose.yaml` with test domains
(`portfolio.dermaga.test`, `kapturae.dermaga.test`); the repositories were not changed. Kapturae's GHCR image refuses
anonymous pulls (`unauthorized`), so its image was built on the workstation from a clean clone of the public repo and
loaded into the VM. Load: `oha` 20 req/s per domain; timelines: one request per domain every 100 ms
(`tmp/evidence/M10/m10b/probe.sh`). Helpers and drafts (gitignored): `tmp/evidence/M10/m10b/`.

| Check | Result | Log file | Excerpt |
| --- | --- | --- | --- |
| Installer over vps-setup, first run | **stops**: vps-setup's table `inet vps_filter` stays loaded next to dermaga's | `tmp/evidence/M10/logs/m10b-install-alongside.log` | `error: live firewall ruleset does not match expected SSH port(s) 4222 after reload` |
| Apps during that failed run | PASS | same | `portfolio 2xx=8401 non-2xx=0 errors=0`, `kapturae 2xx=8401 non-2xx=0 errors=0` |
| Installer again after `sudo nft delete table inet vps_filter` (dermaga's table already live, so no gap) | PASS, no Traefik restart | `tmp/evidence/M10/logs/m10b-install-alongside-2.log` | `2xx=8401 non-2xx=0 errors=0` both; `Traefik restarted during install: no` |
| vps-setup's Traefik files left alone | PASS (unit and sockets keep `# Managed by vps-setup.sh`) | `tmp/evidence/M10/m10b/host-after-install.txt` | — |
| `web.network` | **overwritten** although foreign (DEC-17 says never touched) | same | first line now `# managed by dermaga; network=web` (same `NetworkName=web`, so no effect here) |
| Foreign Traefik files reported | **no**: the startup line has no foreign list, `doctor` is all OK | `journalctl --user -u dermaga` | `Startup reconciliation complete: 0 orphan(s) removed [], 3 file(s) re-rendered, …` |
| sudo password set by the installer | **has no effect**: `/etc/sudoers.d/90-vps-user` still grants `NOPASSWD: ALL` | `tmp/evidence/M10/m10b/host-after-install.txt` | `sudo -n works: YES` |
| Doubled host files | both sets live; vps-setup's sort after dermaga's | same | `vm.swappiness` live 10 (vps-setup) instead of 100 (dermaga) |
| Cutover: vps-setup's 4 Traefik units moved aside, dermaga restarted (writes its own) | **94 s down**: dermaga's pinned image is pulled first | `tmp/evidence/M10/logs/m10b-spike-cutover.log` | `{'200': 72, '000': 7} longest non-200 run 39779 ms` (probe ended before Traefik started at 21:38:38) |
| Same with the image pulled beforehand | one failed request, then 404 (the apps had no route in dermaga yet) | `tmp/evidence/M10/logs/m10b-spike-cutover-prepulled.log` | `{'200': 58, '000': 1, '404': 141}` |
| Rollback: units put back, `daemon-reload`, restart Traefik | **90 s** extra before boot: vps-setup's unit waits for `network-online.target` (inactive until the next boot) | `tmp/evidence/M10/logs/m10b-spike-rollback.log` | `Starting podman-user-wait-network-online.service` … `inactive` (every 0.5 s) |
| Rollback after a reboot (network-online active) | PASS: back to 200 within 2 s | `tmp/evidence/M10/logs/m10b-spike-rollback-2.log` | `kapturae {'404': 60, '000': 1, '200': 97}` |
| Cutover with bridge routes (old containers' labels written as one file-provider file in dermaga's dynamic folder) | PASS: 127 ms | `tmp/evidence/M10/logs/m10b-spike-cutover-bridge.log` | `{'200': 196, '000': 2} longest non-200 run 127 ms` both |
| Certificates after the cutover (`acme.json` copied from the `traefik-acme` volume) | PASS: same serials, no ACME request | same | `portfolio serial=2FE738CC71F8F91A`, `kapturae serial=0C82CF2A90013D73` (as before) |
| Response headers through the bridge vs before | PASS once the app's own middlewares come before `secure@file` | `tmp/evidence/M10/m10b/headers-*.txt` | first try: Kapturae's `Permissions-Policy` replaced by dermaga's default |
| Reboot via SETUP §3.2 | PASS | `tmp/evidence/M10/logs/m10b-reboot-1.log` | `network-online: active` |
| Denied logins last | PASS | `tmp/evidence/M10/logs/m10b-denied-logins.log` | `fail2ban banned the workstation during the denied logins (bans 0 -> 1)` |
| Recreate the apps in dermaga | NOT RUN | — | needs a GitHub App on the reverted VM (owner step) |

From the code, not run: every dermaga deploy proves its route through dermaga's Traefik (`traefik:8099`, DEC-33), so an
app cannot be deployed in dermaga while vps-setup's Traefik still runs. The order in PLAN/MIG-1 ("recreate each app
first, then switch Traefik") therefore becomes: cutover with bridge routes first, then each app moves to dermaga (its
route outranks the bridge router, priority 1), then the bridge entry and the old app are removed.
vps-setup's `vps-prune.timer` runs `podman image prune --all --force --filter until=168h` weekly, which would remove
images dermaga keeps for rollbacks.

Third case, r3p-dev/umimaclean (`07bafc1`, read only): AdonisJS 6 on Node 24, PostgreSQL 18 + PostGIS 3.6 (19
migrations, `CREATE EXTENSION` needs a superuser), proof-photo uploads in `UPLOAD_DIR`, an OSRM routing container with
prebuilt data, scheduled jobs as systemd timers, and no Containerfile for the app yet (its own M12). dermaga v1 apps are
one stateless container without volumes (PRD apps.md); databases with backups are v1.1, volumes and building without a
Containerfile come after v1.0 (PRD summary §7). Not deployed in M10b.

## rc.4 (local, 2026-12-03)

Owner decisions after the spike: findings 2, 5, 6, 7 fixed in code, each red test first; the bridge as a Go
subcommand. All red runs failed for the reason seen on the VM before the fix.

| Finding | Test (red → green) | Red excerpt |
| --- | --- | --- |
| 2: installer stops on the old `inet vps_filter` | `TestInstallRemovesTablesOfTheReplacedFirewallConfig` (`install/`) | `error: live firewall ruleset does not match expected SSH port(s) 22 4222 after reload` |
| 5: foreign `web.network` rewritten | `TestReconcile_ForeignWebNetworkUntouched` | `re-rendered [web.network traefik.container …]; want web.network only reported` |
| 6: foreign Traefik files not named | `TestDoctorForeignTraefikFiles`, `TestReconcileSummaryNamesForeignFiles` | `no traefik owner check`; `undefined: reconcileSummary` (build) |
| 7: cutover waits for dermaga's Traefik image | `TestReconcile_ForeignTraefikImagePulledAhead` | `report.TraefikForeign undefined` (build) |
| Bridge | `internal/migrate`: `TestRenderFromVpsSetupLabels`, `TestRenderRefusesWhatItCannotCarry`, `TestRunWritesAndRemovesTheBridge` | `internal/migrate` did not exist (build) |

`make check`: PASS (`tmp/evidence/M10/logs/rc4-make-check.log`). The existing
`fails_loudly_when_extra_nft_table_accepts_port_22` still passes: only tables the replaced file declared are removed.

Bridge on `dermaga-vm` (still in the spike's bridged cutover state, a build of this tree), `tmp/evidence/M10/logs/m10b-go-bridge.log`:

```text
Wrote /home/server/.local/share/dermaga/traefik/dynamic/vps-setup-bridge.yml. dermaga's Traefik serves these routes of the old containers:
  kapturae-web: Host(`kapturae.dermaga.test`)
  portfolio-web: Host(`portfolio.dermaga.test`)
```

With the spike's Python draft removed, `diff` against the headers taken before the migration
(`tmp/evidence/M10/m10b/headers-before-*.txt` vs `headers-gobridge-*.txt`): identical for both apps. Before writing
it, the file provider was checked on the VM to accept the labels' own spelling (`customresponseheaders`,
`loadbalancer`, `certresolver`) and string values for `priority` (`"100"` outranked `"1"`) and
`redirectregex.permanent` (`"true"` gave 301).

Kapturae's GHCR image: an anonymous manifest request for `ghcr.io/r3p-dev/kapturae:latest` got 401 on 2026-12-03
(portfolio's, as control: 200), so the rehearsal keeps building it from the public repository.

## Rehearsal, part 1 (2026-12-03, `v0.10.0-rc.4` = `740a116`, clean `vps-setup`)

| Check | Result | Log file | Excerpt |
| --- | --- | --- | --- |
| Release workflow for rc.4; notes = CHANGELOG `[0.10.0-rc.4]` (plus the Install block) | PASS | `tmp/evidence/M10/logs/rc4-release-body.log` | `run: v0.10.0-rc.4 success 740a116`, `notes = CHANGELOG [0.10.0-rc.4] section` |
| Kapturae's GHCR image public (owner) | PASS | `tmp/evidence/M10/logs/m10b-ghcr-anon.log` | `ghcr.io/r3p-dev/kapturae:latest anonymous manifest: 200` (portfolio: 200) |
| Revert to `vps-setup` (owner approved), cold start | PASS | `tmp/evidence/M10/logs/rh-revert.log` | `<on_reboot>restart</on_reboot>` |
| Label deploys with the published images (`vps deploy`, test domains, Pebble) | PASS | `tmp/evidence/M10/logs/rh-before-deploy.log` | `portfolio-web ghcr.io/r3p-dev/portfolio:latest`, `kapturae-web ghcr.io/r3p-dev/kapturae:latest` |
| Installer of rc.4 over clean vps-setup, one run, under `oha` 20 req/s per app | PASS, no Traefik restart | `tmp/evidence/M10/logs/rh-install-rc4.log` | `✓ removed the old firewall table inet vps_filter (from the previous /etc/nftables.conf)`; `2xx=8401 non-2xx=0 errors=0` both |
| Live firewall afterwards | PASS | `tmp/evidence/M10/logs/rh-alongside-checks.log` | `table inet dermaga` only |
| vps-setup's `web.network` left alone | PASS | same | `# Managed by vps-setup.sh — shared network between Traefik and public services` |
| Startup log names foreign files | PASS | same | `Foreign files left alone (no dermaga marker): …, web.network, traefik.container, traefik-http.socket, traefik-https.socket; see \`dermaga doctor\`` |
| `doctor` "traefik owner" (also in the installer's health check) | WARN as intended | same | `[WARN] traefik owner  not written by dermaga, so left alone: traefik.container, traefik-http.socket, traefik-https.socket; …` |
| dermaga's Traefik image pulled ahead in the background | PASS | same | daemon started 22:58:38, `image pull … traefik@sha256:aa942a00…` 23:00:04 (85 s, panel already up) |
| First-run (password from the gitignored file, TOTP skipped as on earlier VM states) and hook domain `hooks.dermaga.test` | PASS | `tmp/evidence/M10/logs/rh-first-run.log` | `verify-token: 200` … `hook domain: 200`, `"setup_state": "domain_set"`, `"a_matches": true` |

The hook domain's certificate stays `requesting` until the cutover: only dermaga's Traefik reads dermaga's files.
Connect GitHub needs only a saved hook domain (`handleStartGitHubManifest`), so the GitHub App can be created now.

## Rehearsal, part 2 (2026-12-03, `v0.10.0-rc.4`, following `docs/MIGRATING-FROM-VPS-SETUP.md`)

The owner created the GitHub App (`dermaga-vm`) and installed it on dermaga-test-app, portfolio, kapturae and
umimaclean; umimaclean was not deployed or touched (v1.1 test case). Panel steps went through the panel's API with
the same requests the pages send (`tmp/evidence/M10/m10b/api.sh`). Load in every step: `oha` 20 req/s per app plus
one request per app every 100 ms (`measure.sh`, `panel-step.sh`). "Who serves" = bytes sent by each candidate
container during 200 requests (`who-serves.sh`); headers are diffed against those taken before the move.

| Guide step | Result | Log file | Excerpt |
| --- | --- | --- | --- |
| GitHub: the three repos in the panel | PASS | `api.sh GET /api/settings/github` | `"repositories":["r3p-dev/dermaga-test-app","r3p-dev/kapturae","r3p-dev/portfolio","r3p-dev/umimaclean"]` |
| 1.3 copies, 3.1 `vps-prune.timer` off, 4.1 image, 4.2 `acme.json`, 4.3 bridge | PASS (1.3 needed `sudo chown`, added to the guide) | `tmp/evidence/M10/logs/rh-steps-1-4.log` | `disabled`; `Wrote …/vps-setup-bridge.yml` with both routes |
| 5 cutover | PASS, Traefik restarted once | `tmp/evidence/M10/logs/rh-cutover.log` | `{'200': 294, '000': 2} longest non-200 run 139 ms`; `2xx=878 … errors=23` (`tls handshake eof`: 20, `UnknownIssuer`: 3) both apps; `[OK  ] traefik owner` |
| Certificates and headers after the cutover | PASS | `rh-headers-cutover.log` | same serials as before (`127EA979D72C1B0D`, `340C34E9EE12A8FD`); headers identical |
| (test only) Traefik `le` → Pebble | one more restart, not a guide step | `tmp/evidence/M10/logs/rh-pebble-dermaga.log` | `traefik restarted (traefik.yml changed: yes, account reset: no)` |
| 6 portfolio, real domain | PASS, 0 failed | `tmp/evidence/M10/logs/rh-move-portfolio.log` | `deployment … "status":"active" (after 157 s)`; `2xx=18001 non-2xx=0 errors=0` both; `app-portfolio-r1: 21894204 bytes`, `portfolio-web: 0 bytes` |
| Back for one app (delete in dermaga) | works; **6 of 1201 failed** (rc.4 stops the container before the route goes; fixed for rc.5) | `tmp/evidence/M10/logs/rh-perapp-back-portfolio.log` | `codes={"200":1195,"502":1,"504":5}`; `portfolio-web: 21893932 bytes` |
| Forward again (recreate, cached build) | PASS, 0 failed | `tmp/evidence/M10/logs/rh-move-portfolio-2.log` | `(after 25 s)`; `2xx=7201 … errors=0` |
| Back to vps-setup, everything | PASS | `tmp/evidence/M10/logs/rh-total-back.log` | `longest non-200 run 430 ms`; `2xx=965 non-2xx=7 errors=29` (404 ×7 while vps-setup's Traefik found the containers); `portfolio-web: 21893932 bytes` |
| Forward again (step 5; plus a test-only `restart traefik` because Pebble made `traefik.yml` foreign) | PASS | `tmp/evidence/M10/logs/rh-cutover-2.log` | `longest non-200 run 259 ms`; `2xx=842 … errors=59`; headers identical |
| 6.2 `vps remove portfolio --yes`, bridge | PASS, 0 failed | `tmp/evidence/M10/logs/rh-remove-portfolio.log` | bridge now only `kapturae-web` |
| 6 Kapturae on `kapturae-new.dermaga.test` | PASS, 0 failed | `tmp/evidence/M10/logs/rh-create-kapturae.log` | `(after 142 s)`; `2xx=18001 … errors=0` both |
| Own headers (defaults with Kapturae's `Permissions-Policy`) on the temporary domain | PASS | `tmp/evidence/M10/logs/rh-kapturae-headers.log` | `kapturae-new: headers identical to the old kapturae` |
| Domains: temporary → `kapturae.dermaga.test` | PASS, 0 failed | `tmp/evidence/M10/logs/rh-kapturae-domain.log` | `2xx=1201 … errors=0` both; `app-kapturae-r1: 21174932 bytes`, `kapturae-web: 0 bytes`; serial `340C34E9EE12A8FD` |
| 6.2 `vps remove kapturae --yes`, bridge | PASS, 0 failed | `tmp/evidence/M10/logs/rh-remove-kapturae.log` | `No container with Traefik labels is running any more; removed …/vps-setup-bridge.yml.` |
| 7.1–7.2 clean-up | PASS, 0 failed | `tmp/evidence/M10/logs/rh-cleanup.log` | `left: ` (nothing named `*vps*` in `/etc`, `/usr/local/bin` but the sudoers file) |
| 7.3 sudoers last | PASS | `tmp/evidence/M10/logs/rh-sudoers.log` | `passwordless before: yes`, `sudo with the password: works`, `passwordless after: no: sudo now asks for the password` |
| 7.4 reboot via SETUP §3.2 | PASS | `tmp/evidence/M10/logs/rh-reboot.log` | apps 200, headers identical, `swappiness 100` (dermaga's) |
| Denied logins last (`DERMAGA_SUDO_PASS_FILE` now needed: sudo asks for the password) | PASS | `tmp/evidence/M10/logs/rh-denied-logins.log` | `bans 0 -> 1`, unban proven |

`doctor` after the reboot: `traefik owner` names `traefik.yml` (rewritten for Pebble, test only), `dns resolver`
(test resolver), `totp` (skipped on purpose), `network-online` 5.6 s and `domains dns` from the CLI's system
resolver (as in the rc.1 run); every other check OK. The test DNS record of `kapturae-new.dermaga.test` was not
removed (Pebble's test containers do not survive a reboot, so `test_dns.sh forget` found no DNS server); harmless,
replayed by the next `setup_pebble.sh up`.

rc.5 (local): `TestRemoveApp_RouteGoesBeforeTheContainer_APP9` red first (`the container was stopped while its route
was still on disk`), green after `RemoveApp` removes the route, waits `DrainGrace`, then stops the releases.

## rc.5 VM run (2026-12-03, `v0.10.0-rc.5` = `916a621`, migrated server)

| Check | Result | Log file | Excerpt |
| --- | --- | --- | --- |
| Release workflow for rc.5; notes = CHANGELOG `[0.10.0-rc.5]` (plus the Install block) | PASS | `tmp/evidence/M10/logs/rc5-release-body.log` | `run: v0.10.0-rc.5 success 916a621`, `notes = CHANGELOG [0.10.0-rc.5] section` |
| Panel update rc.4 → rc.5 under `oha` 20 req/s per app | PASS, **no Traefik restart** | `tmp/evidence/M10/logs/rh-panel-update-rc5.log` | `2xx=3001 non-2xx=0 errors=0` both apps; `"outcome":"updated","from":"v0.10.0-rc.4","to":"v0.10.0-rc.5"`; same Traefik InvocationID |
| Installed binary = the release's | PASS | `tmp/evidence/M10/logs/rh-rc5-binary-sha.log` | `4c44cd0e60edc8adde0805181a9b8476279a3003b9b591f40bbf0ca40ae35d4a` both |
| A plain labelled container (`podman run` with Traefik labels for `rollback.dermaga.test`) plus `dermaga migrate bridge` | **found a bug**: no middleware labels gave `"middlewares": {}`, which Traefik refuses for the whole file provider | `tmp/evidence/M10/logs/rh-rb-prepare.log`, `rh-bridge-empty-mw.log` | `middlewares cannot be a standalone element (type map[string]*dynamic.Middleware)`; file removed at once, no route changed meanwhile |
| Fix for rc.6, red first | PASS | `go test ./internal/migrate` | `TestRenderLeavesOutEmptySections`: `empty "middlewares" section` before, green after |
| Bridge from a build of the fixed tree (daemon stays rc.5) | PASS | `tmp/evidence/M10/logs/rh-rb-bridge-fixed.log` | no empty section, no Traefik error; `rollback-web: 21893800 bytes sent during 200 requests` |
| A dermaga app for the same domain takes over | PASS, 0 failed | `tmp/evidence/M10/logs/rh-rb-create.log` | `2xx=6001 … errors=0` on all three domains; `app-rollbacktest-r1: 21893932 bytes`, `rollback-web: 0 bytes` |
| Going back for one app on rc.5: delete the dermaga app | **PASS, 0 failed** (rc.4: 6 of 1201) | `tmp/evidence/M10/logs/rh-rb-delete-rc5.log` | `2xx=1201 non-2xx=0 errors=0` on all three domains; delete answered after 10.6 s (drain); `rollback-web: 21893800 bytes` |
| Test setup removed | PASS | `tmp/evidence/M10/logs/rh-rb-cleanup.log` | `removed …/vps-setup-bridge.yml`; container, build and test DNS record gone |
| `seed.sh` (current demo domains) + M7/M8 invariants | PASS | `tmp/evidence/M10/logs/rh-seed.log` | `PASS: M7 invariants hold` |
| Traefik restarted once to clear the stale file-provider error from `doctor` | PASS | `tmp/evidence/M10/logs/rh-traefik-restart-clean.log` | `[OK  ] traefik file provider`; that restart: 23 of 601 failed per app, as at the cutover |
| Denied logins last | PASS | `tmp/evidence/M10/logs/rh-denied-logins-rc5.log` | `fail2ban banned the workstation during the denied logins (bans 1 -> 2)`, unban proven |

The demo state is now the migrated server (portfolio and Kapturae in dermaga, hook domain set); M8's demo apps were
erased by the approved revert.

## rc.6 VM run (2026-12-03, `v0.10.0-rc.6` = `464aa4c`, migrated server)

| Check | Result | Log file | Excerpt |
| --- | --- | --- | --- |
| Release workflow for rc.6; notes = CHANGELOG `[0.10.0-rc.6]` (plus the Install block) | PASS | `tmp/evidence/M10/logs/rc6-release-body.log` | `run: v0.10.0-rc.6 success 464aa4c`, `notes = CHANGELOG [0.10.0-rc.6] section` |
| Panel update rc.5 → rc.6 under `oha` 20 req/s per app | PASS, **no Traefik restart** | `tmp/evidence/M10/logs/rh-panel-update-rc6.log` | `2xx=3001 non-2xx=0 errors=0` both apps; `"outcome":"updated","from":"v0.10.0-rc.5","to":"v0.10.0-rc.6"`; same Traefik InvocationID |
| Installed binary = the release's | PASS | `tmp/evidence/M10/logs/rh-rc6-binary-sha.log` | `8782f5a3116f588c9706c3cf205a836ff4025737dc86e8ed7ca9787838833776` both |
| Plain labelled container without middleware labels (`rollback.dermaga.test`) plus `dermaga migrate bridge` (rc.6) | PASS | `tmp/evidence/M10/logs/rh-bridge-check-rc6.log` | only `routers` and `services` in the file, `empty sections: 0`; `rollback.dermaga.test: 200`; `rollback-web: 21894496 bytes sent during 200 requests` |
| An unrelated app route change loads while the bridge file exists (portfolio: own headers with `X-Bridge-Check`, then back to server defaults) | PASS | same | `X-Bridge-Check present after 1s`, `absent after 1s`; `portfolio: headers identical to before`, `kapturae: headers identical to before`; Traefik log since the bridge: `none`; `[OK  ] traefik file provider` |
| Test setup removed | PASS | same | `removed …/vps-setup-bridge.yml`; container and test DNS record gone |
| `seed.sh` (current demo domains) + M7/M8 invariants | PASS | `tmp/evidence/M10/logs/rh-seed-rc6.log` | `PASS: M7 invariants hold`; `doctor` WARN/FAIL only the test-environment ones listed under "Rehearsal, part 2" |
| Denied logins last | PASS | `tmp/evidence/M10/logs/rh-denied-logins-rc6.log` | `fail2ban banned the workstation during the denied logins (bans 2 -> 4)`, unban proven |

## Suggested commits

`scripts/check-commits tmp/evidence/M10/commits-m10a.plan` (summary lines):

```text
PASS static checks: 8 commits, 33 paths
PASS commit 1: docs(plan): mark M9 completed and start M10 (log: .check-logs/commits/commit1.log)
PASS commit 2: feat(store): back up the database before running a migration (log: .check-logs/commits/commit2.log)
PASS commit 3: feat(update): add release check, verified download and update job (log: .check-logs/commits/commit3.log)
PASS commit 4: feat(api): add update routes, update commands and health endpoint (log: .check-logs/commits/commit4.log)
PASS commit 5: feat(ui): add the Settings Updates tab (log: .check-logs/commits/commit5.log)
PASS commit 6: feat(install): update through the installed dermaga's update job (log: .check-logs/commits/commit6.log)
PASS commit 7: build(release): publish the version's CHANGELOG section as notes (log: .check-logs/commits/commit7.log)
PASS commit 8: docs(update): document updating dermaga and record M10a evidence (log: .check-logs/commits/commit8.log)
```

After the rc.1 VM run, `scripts/check-commits tmp/evidence/M10/commits-rc1-vm.plan` (summary lines):

```text
PASS static checks: 5 commits, 12 paths
PASS commit 1: fix(update): accept older dermaga without /api/health on rollback (log: .check-logs/commits/commit1.log)
PASS commit 2: fix(ui): wrap long messages on the Updates tab (log: .check-logs/commits/commit2.log)
PASS commit 3: test(ui): run the Updates browser tests on Chromium (log: .check-logs/commits/commit3.log)
PASS commit 4: test(vm): add a test release source for update checks (log: .check-logs/commits/commit4.log)
PASS commit 5: docs(update): record the v0.10.0-rc.1 VM run and upgrade notes (log: .check-logs/commits/commit5.log)
```

For rc.3, `scripts/check-commits tmp/evidence/M10/commits-rc3.plan` (summary lines):

```text
PASS static checks: 3 commits, 8 paths
PASS commit 1: fix(update): write update_started before the restarting state (log: .check-logs/commits/commit1.log)
PASS commit 2: fix(update): accept a 404 only from versions before /api/health (log: .check-logs/commits/commit2.log)
PASS commit 3: docs(update): record the failed rc.2 release and prepare rc.3 (log: .check-logs/commits/commit3.log)
```

After the rc.3 VM run, `scripts/check-commits tmp/evidence/M10/commits-rc3-vm.plan` (summary lines):

```text
PASS static checks: 1 commits, 3 paths
PASS commit 1: docs(update): record the v0.10.0-rc.3 VM run and upgrade notes (log: .check-logs/commits/commit1.log)
```

For rc.4, `scripts/check-commits tmp/evidence/M10/commits-rc4.plan` (summary lines):

```text
PASS static checks: 5 commits, 14 paths
PASS commit 1: fix(install): remove the tables of the replaced nftables.conf (log: .check-logs/commits/commit1.log)
PASS commit 2: feat(doctor): warn about Traefik files written by another tool (log: .check-logs/commits/commit2.log)
PASS commit 3: fix(reconciler): leave a foreign web.network alone (log: .check-logs/commits/commit3.log)
PASS commit 4: feat(migrate): add dermaga migrate bridge (log: .check-logs/commits/commit4.log)
PASS commit 5: docs(migrate): prepare v0.10.0-rc.4 (log: .check-logs/commits/commit5.log)
```

`scripts/check-commits tmp/evidence/M10/commits-rc6-run.plan` (summary lines):

```text
PASS static checks: 1 commits, 3 paths
PASS commit 1: docs(evidence): record the rc.6 VM run (log: .check-logs/commits/commit1.log)
```
