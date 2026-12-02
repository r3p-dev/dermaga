# Evidence: M10 (0.10.0) — Updating dermaga, migration guide

Commit under review: working tree on `1fc726d` (`v0.9.0`), dirty: the M10a changes are not committed yet
(owner commits; suggested commits in the report). Checkpoint: **M10a local part** (for `v0.10.0-rc.1`). The VM
run follows the owner's `v0.10.0-rc.1` tag.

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
| Browser (Firefox, the project's configured browser): same tests | **FAIL** | `tmp/evidence/M10/logs/browser-updates-firefox.log` | see below; Firefox content process segfault, open question |
| `make check` (no deprecation warnings) | PASS | `tmp/evidence/M10/logs/make-check.log` | see below |
| VM: upgrade `v0.9.0` → rc.1 under `oha`, tampered checksum, failing binary restored, migrate-then-crash restored, manual rollback | NOT RUN | — | after the owner tags `v0.10.0-rc.1` (PLAN M10 "VM proof") |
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
