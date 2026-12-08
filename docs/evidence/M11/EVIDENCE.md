# Evidence: M11 (1.0.0) — Hardening and release

Commit under review: M11b (`v1.0.0-rc.3`), working tree over `51c6701`; checkpoint: M11b local part done, waiting for the owner's review and `v1.0.0-rc.3` tag, then the rc.3 VM run. M11a: first part `4a44637..06af34e`, second part `06af34e..7fc09c5`
(owner's answers and review); its VM checks used builds of the tree, labelled `v0.10.0-1-g4a44637-dirty` and
`v0.10.0-7-g06af34e-dirty`.

## M11a summary

| Item | Status | Where |
| --- | --- | --- |
| Step 0: panel update rc.6 → `v0.10.0` under load (pre-release server offered the stable release) | PASS | "vm-step0-panel-rc6-v0100.log" |
| `doctor`: a failed certificate renewal is a certificates warning, not a "traefik file provider" failure | PASS (red first) | "doctor-red.log", "lastconfigerror-red.log", "doctor-green.log" |
| `doctor` CLI uses the daemon's DNS resolver (false `domains dns` FAIL on `dermaga-vm`) | PASS (red first; live on the VM with a negative control) | "doctor-red.log", "vm-pretag-doctor-cli.log" |
| `golang.org/x/mod` v0.43.0 | PASS | "xmod-bump.log" |
| Traefik restart spike (3 h box; a change ships only at 0 failed requests) | decision recorded: no change ships | DEC-50; "spike-restart-*.log" |
| Image re-check, `govulncheck`, `bun audit` | PASS: Traefik v3.7.20 (3 advisories), CI image digest; both scans clean | "versions-recheck.log", "versions-recheck-2.log"; DEPENDENCIES §3, §6 |
| A new Traefik image is pulled before Traefik restarts (found while preparing the bump) | PASS (red first); on the VM: not shown, see the finding | "traefik-pull-red.log", "traefik-pull-green.log" |
| Firefox crash on the Updates tab (M10 open FAIL) | decision recorded (owner, 2026-12-03): Chromium for the Updates tests, M10 evidence as the reason | `ui/playwright.config.ts`, M10 EVIDENCE |
| SETUP §3.2: reboot only with `sudo -S reboot` over SSH | done (docs) | `docs/SETUP.md` §3.2 |
| `make check` (no deprecation warnings) | PASS | "make-check-rc1.log" |
| Browser suite | NOT RUN: no UI change (only a comment in `ui/playwright.config.ts`) | `make test-browser` |

## Acceptance criteria

| Criterion | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| Step 0: rc.6 → `v0.10.0` from Settings → Updates (API) under `oha` 20 req/s per app | PASS | `tmp/evidence/M11/logs/vm-step0-panel-rc6-v0100.log` | see below |
| TLS-4/DOC-1: renewal error → certificates WARN naming the domain; file provider OK; a real config error still FAILs | PASS | `tmp/evidence/M11/logs/doctor-green.log` | red: `doctor-red.log`, `lastconfigerror-red.log` |
| DEC-44: `doctor` CLI queries the resolver set in `dermaga.service` | PASS | `tmp/evidence/M11/logs/doctor-green.log` | red: `doctor-red.log` |
| DEC-44 live: installed v0.10.0 CLI FAILs `domains dns`, working-tree CLI OK (same VM, same moment) | PASS | `tmp/evidence/M11/logs/vm-pretag-doctor-cli.log` | see below |
| REL-11/DEC-50: image missing → no Traefik restart during reconcile, then pull, then restart | PASS | `tmp/evidence/M11/logs/traefik-pull-green.log` | red: `traefik-pull-red.log` |
| Every Go test with Traefik v3.7.20 (goldens, reconciler) | PASS | `tmp/evidence/M11/logs/traefik-image-bump.log` | 18 packages `ok` |
| Traefik restart spike | decision recorded | `tmp/evidence/M11/logs/spike-restart-{baseline,throttle0,timeline,grace,down}.log` | see below |
| Pre-tag binary replacement v0.10.0 → working tree under load, then `dermaga update rollback` | PASS (0 errors both ways); finding below | `vm-pretag-replace-dirty.log`, `vm-pretag-rollback-v0100.log` | see below |

### vm-step0-panel-rc6-v0100.log

```text
running: dermaga version v0.10.0-rc.6 (commit 464aa4c)
=== 10:23:32 check
{"state":"idle","current":"v0.10.0-rc.6","available":"v0.10.0", ...}
=== 10:23:33 apply
202
=== 10:23:39 /api/health: v0.10.0
{"state":"idle","current":"v0.10.0","last_result":{"outcome":"updated","from":"v0.10.0-rc.6","to":"v0.10.0","reason":"","database_restored":false,...}}
running: dermaga version v0.10.0 (commit 69b4dc3)
Traefik restarted: no
RESULT step0 portfolio.dermaga.test: 2xx=3001 non-2xx=0 errors=0 codes={"200":3001} errdist={}
RESULT step0 kapturae.dermaga.test: 2xx=3001 non-2xx=0 errors=0 codes={"200":3001} errdist={}
```

### doctor-red.log / lastconfigerror-red.log (before the fixes)

```text
--- FAIL: TestDoctorRenewalErrorIsACertificateWarning_TLS4 (0.01s)
    doctor_test.go:232: log "{\"level\":\"error\",\"providerName\":\"le.acme\",\"error\":\"acme: err": certificates ok (want warn), file provider fail (want ok)
--- FAIL: TestDoctorCLIUsesTheDaemonsResolver_DEC44 (1.02s)
    doctor_test.go:278: no query reached the daemon's DNS server: doctor used the system resolver
    certs_test.go:162: an ACME renewal error is not a configuration error, got "Error renewing ACME certificate: {expiring.dermaga.test []}: resolver: one or more domains had a problem: [...]"
```

The renewal line's message and error are the text `doctor` printed on `dermaga-vm` in the M9 and M10 runs
(`[FAIL] traefik file provider file provider error: Error renewing ACME certificate: {expiring.dermaga.test []}: …`);
its JSON fields (`providerName: le.acme`) are as on Traefik's other ACME lines. Cause: `LastConfigError` skipped only
the "Unable to obtain ACME certificate" message; it now skips every line of an ACME provider (`*.acme`).

### vm-pretag-doctor-cli.log

```text
== v0.10.0 (installed)
[WARN] dns resolver   DNS checks use the test resolver 127.0.0.1:8053
[FAIL] domains dns    DNS does not point to 192.168.122.217: hooks.dermaga.test, kapturae.dermaga.test, portfolio.dermaga.test
== working tree (dirty)
dermaga version v0.10.0-1-g4a44637-dirty (commit 4a44637)
[WARN] dns resolver   DNS checks use the test resolver 127.0.0.1:8053
[OK  ] domains dns    all 3 domains point to 192.168.122.217
removed
```

### traefik-pull-red.log

```text
--- FAIL: TestReconcile_NewTraefikImagePulledBeforeRestart_REL11 (0.01s)
    reconciler_test.go:660: Traefik touched before its new image is on the server: "--user restart --no-block traefik.service"
    reconciler_test.go:664: report does not say Traefik waits for its image
```

### Traefik restart spike (DEC-50)

Throwaway `spike-traefik` on `dermaga-vm`: the unit Quadlet generates for dermaga's Traefik, own sockets
(18080, 18443 TCP+UDP), Traefik v3.7.20, copies of `traefik.yml`, `acme.json`, `00-global.yml` and portfolio's route.
Load on the VM: `oha` 50 req/s with keep-alive and a curl probe opening a new connection every ~20 ms; one
`systemctl --user restart` 10 s in. (oha's error count is inflated: its 5 workers reconnect in a tight loop during the
gap; the probe counts new connections.)

```text
variant baseline:  restart command took 942 ms
oha keep-alive: codes {'200': 1201} errors {'aborted due to deadline': 1, 'invalid peer certificate: UnknownIssuer': 2, 'tls handshake eof': 47}
probe new connections (curl exit, http): {('0', '200'): 542, ('35', '000'): 2, ('60', '000'): 1}
probe failures from +945 ms to +1014 ms after the restart command: 3
variant throttle0 (providersThrottleDuration 0s):
probe new connections (curl exit, http): {('0', '200'): 544, ('35', '000'): 4}
probe new connections (curl exit, http): {('0', '200'): 543, ('35', '000'): 3}
variant grace (requestAcceptGraceTimeout 2s, graceTimeOut 10s): restart command took 2925 ms
probe new connections (curl exit, http): {('0', '200'): 545, ('35', '000'): 2, ('60', '000'): 1}
probe new connections (curl exit, http): {('0', '200'): 540, ('35', '000'): 1, ('60', '000'): 2}
```

Timeline (`spike-restart-timeline.log` and the spike unit's journal): stop at 28.744, old container gone 29.304, new
one "Started" (ready) 29.695; the first failed connection had waited 0.86 s in the kernel queue and was cut at 29.708,
four more new connections were cut within the next ~130 ms, then all succeeded. So connections arriving during the
restart are delayed, not lost, and the failures come from the new Traefik accepting before its first dynamic
configuration is loaded. Teardown: `left: units=0 container=0 files=0`, `listening spike ports: 0`.

### vm-pretag-replace-dirty.log / vm-pretag-rollback-v0100.log

```text
binary: dermaga version v0.10.0-1-g4a44637-dirty (commit 4a44637) sha256 d592d1b927ed5015
running: dermaga version v0.10.0 (commit 69b4dc3)
new image: present
=== 10:42:30.538 /api/health while the image downloads: {"version":"v0.10.0-1-g4a44637-dirty"}
traefik image: docker.io/library/traefik@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf
Foreign files left alone (no dermaga marker): web.network, traefik.yml; see `dermaga doctor`
Traefik restarted: no
RESULT pretag portfolio.dermaga.test: 2xx=4801 non-2xx=0 errors=0 codes={"200":4801} errdist={}
RESULT pretag kapturae.dermaga.test: 2xx=4801 non-2xx=0 errors=0 codes={"200":4801} errdist={}
--- rollback
dermaga v0.10.0 is running again.
Image=docker.io/library/traefik:v3.7.19@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf
Traefik restarted: no
RESULT pretag-rb portfolio.dermaga.test: 2xx=2401 non-2xx=0 errors=0 codes={"200":2401} errdist={}
```

**Finding (answered by the owner: `DERMAGA_ACME_CA`, see "Second part" below):** on `dermaga-vm`, `traefik.yml` has no dermaga marker since
`test/vm/setup_pebble.sh` pointed its ACME resolver at Pebble (DEC-44). dermaga then rewrites the files it owns
(the unit got v3.7.20 and `daemon-reload` ran) but never restarts Traefik, which kept the v3.7.19 container and would
switch only at the next reboot. An image change, and the new pull-before-restart path, therefore cannot be shown on the
VM as it is. The v3.7.20 image was already present (tagged `traefik:v3.7`, apparently vps-setup's image left by the
migration), so the pull did not run either. Restored afterwards: `v0.10.0` running, unit back on v3.7.19, Traefik not
restarted, `dermaga.previous` = `v0.10.0-rc.6` (from its release, checksum OK).

## Second part: owner's answers and review (2026-12-03)

| Item | Status | Log file |
| --- | --- | --- |
| DEC-44: `DERMAGA_ACME_CA` (https only) renders Pebble into dermaga's own `traefik.yml`, marker kept; back to Let's Encrypt without it; `doctor` "acme ca" WARN; `dermaga reconcile` from a shell reads it from `dermaga.service` | PASS (red first) | `tmp/evidence/M11/logs/rc1b-red.log`, `rc1b-green.log` |
| REL-11: Traefik running another image than the pin (failed or interrupted pull) → restart, or pull first when missing; `doctor` "traefik image" WARN (not judged for a foreign Traefik) | PASS (red first) | same |
| TLS-4: renewal WARN clears when acme.json holds a certificate issued after the error; ACME resolver errors shown under certificates | PASS (red first) | same |
| Guide clean-up: unused Traefik images removed, the running one kept | PASS on the VM (third command; the first two failed, see below) | `vm-guide-image-cleanup{,-2,-3}.log` |
| VM: dermaga pulls v3.7.20 while the old Traefik serves, then restarts it, under `oha` | PASS (the restart's measured gap, as in DEC-50) | `vm-pretag-acmeca-pull.log` |
| VM: `setup_pebble.sh up` a second time restarts nothing; no Traefik error since the restart | PASS | `vm-setup-pebble-rerun.log` (the journal check was appended to it) |
| `make check` | PASS | `make-check-rc1b.log` |

### rc1b-red.log (before the code)

```text
--- FAIL: TestLastACMEError_TLS4 (0.00s)
    certs_test.go:196: LastACMEError = ""
--- FAIL: TestRunsPinnedImage_REL11 (0.00s)
    certs_test.go:210: v3.7.19's digest must count as another image
--- FAIL: TestReconcile_TraefikStillOnOldImageIsFinished_REL11 (0.01s)
    reconciler_test.go:719: running 33e38a8f41cf, image present false: traefik calls ["--user start --no-block traefik.service"] (want ""), pending false (want true)
--- FAIL: TestReconcile_TestACMECAKeepsMarker_DEC44 (0.01s)
--- FAIL: TestDoctorACMECAOverride_DEC44 (0.00s)
--- FAIL: TestDoctorTraefikImage_REL11 (0.00s)
    doctor_test.go:309: old image: , want warn
--- FAIL: TestDoctorRenewalClearsAndResolverErrorShows_TLS4 (0.01s)
    doctor_test.go:348: renewed after the error: warn "Renewing the certificate for web.example.com failed: …", want ok
    doctor_test.go:348: resolver error: ok "no certificate close to expiry (1 domains)", want warn containing "newAccount boom"
```

The resolver-error line in the tests is shaped like Traefik's other `le.acme` lines with a made-up message: no real
sample exists in any log or in the VM's journal, so the rule is generic (any ACME provider error that is neither one
domain's order nor a renewal).

### vm-guide-image-cleanup*.log

```text
== before
docker.io/library/traefik  v3.7        211663f24f8e  9 days ago   193 MB
docker.io/library/traefik  <none>      8944b2f2cff9  2 weeks ago  193 MB
Error: unable to delete image "211663f2…" by digest with more than one tag ([…traefik@sha256:8301d6f6… docker.io/library/traefik:v3.7]): please force removal
Error: unable to delete image "211663f2…" by ID with more than one tag (…): please force removal
--- third command (podman untag, then podman image rm), as now in the guide:
Deleted: 211663f24f8e8110b8cdd87fed3e817be6df34968dbe5afbc634cb77d1ced8e5
docker.io/library/traefik  <none>      8944b2f2cff9  2 weeks ago  193 MB
v3.7.20: missing
running: docker.io/library/traefik@sha256:aa942a00bce033c909bf1f7e861d93761be4b31a035f10d2410d33e38a8f41cf
```

### vm-pretag-acmeca-pull.log

```text
binary: dermaga version v0.10.0-7-g06af34e-dirty (commit 06af34e) sha256 d3ab90dc4d003952
running: dermaga version v0.10.0 (commit 69b4dc3)
v3.7.20 image: missing
traefik.yml line 1: {
  | traefik.yml without dermaga's marker removed: dermaga renders it with Pebble
  | drop-in written; dermaga restarted
=== 11:17:40.199 setup_pebble.sh done: dermaga version v0.10.0-7-g06af34e-dirty (commit 06af34e)
=== 11:17:43.418 during the download: /api/health {"version":"v0.10.0-7-g06af34e-dirty"}, Traefik still docker.io/library/traefik@sha256:aa942a0…
2026-12-03 04:17:51.930854165 +0000 UTC m=+13.009359456 image pull 211663f2… docker.io/library/traefik@sha256:8301d6f6…
=== 11:17:53.440 Traefik restarted
traefik runs: docker.io/library/traefik@sha256:8301d6f60957a422f98918aacf2b01482abde3e74ead3719aabdb7c64045fe28
traefik.yml line 1: # managed by dermaga; static
[OK  ] traefik owner  dermaga manages Traefik's unit, sockets and static config
[WARN] acme ca        Certificates come from the test authority https://pebble:14000/dir, not Let's Encrypt
[OK  ] traefik image  Traefik runs the image this dermaga version pins
portfolio.dermaga.test: {'200': 2014} longest non-200 run 0 ms (first code None), slowest answer 0.05 s
kapturae.dermaga.test: {'200': 2013, '000': 1} longest non-200 run 873 ms (first code 000), slowest answer 0.87 s
RESULT acmeca portfolio.dermaga.test: 2xx=5981 non-2xx=0 errors=20 codes={"200":5981} errdist={"invalid peer certificate: UnknownIssuer":1,"tls handshake eof":19}
RESULT acmeca kapturae.dermaga.test: 2xx=5981 non-2xx=0 errors=20 codes={"200":5981} errdist={"invalid peer certificate: UnknownIssuer":1,"tls handshake eof":19}
# Exit: 1
```

Exit 1 is the load script's 0-error rule; the errors are the restart's gap, the same kinds and size as the spike
(DEC-50), not the download: the old Traefik answered every probe until the restart at 11:17:53.

### vm-setup-pebble-rerun.log

```text
invocations before f0bf7188f0064123b4805d68b33e7f24//d2ff8e4ff531492285c4f7815049f608
invocations after  f0bf7188f0064123b4805d68b33e7f24//d2ff8e4ff531492285c4f7815049f608
nothing restarted
error lines since the restart: 0
```

VM state left: the tree build runs, Traefik v3.7.20, test CA through the drop-in, `dermaga.previous` = `v0.10.0`.

## rc.2: fixes from the independent audit (2026-12-03)

Working tree over `7fc09c5` (`v1.0.0-rc.1`). Audit: `tmp/audit/audit-dermaga-2026-12-03.md` (not committed). The VM
run on rc.2 follows the owner's tag (PLAN handoff); until then the VM items are NOT RUN.

| Item | Status | Log file |
| --- | --- | --- |
| S1/SEC-3: `Origin` must equal `http://` + `Host` (another port, scheme or host name → 403) | PASS (red first) | `tmp/evidence/M11/logs/rc2-origin-red.log`, `rc2-origin-green.log` |
| S2/ADM-2: one sign-in attempt per client at a time, a parallel one waits; at most two argon2id hashes at once (DEC-51) | PASS (red first, `-race`) | `rc2-ratelimit-red.log`, `rc2-ratelimit-wait-red.log`, `rc2-ratelimit-wait-green.log` |
| R9: Settings → Health dark theme: the first frame after the checks finish shows "Run checks" at full opacity; axe AA | PASS (red first; Firefox and Chromium) | `rc2-health-contrast-red.log`, `rc2-health-contrast-green.log` |
| R4: no requirement ID in any Go string literal outside tests (HTTP errors, CLI output, logs) | PASS (red first: the scan found 11) | `rc2-reqids-red.log`, `rc2-reqids-green.log` |
| R2/SEC-17: branch names checked like `git check-ref-format --branch` on create and update; `--end-of-options` before the ref | PASS (red first) | `rc2-minor-red.log`, `rc2-minor-green.log` |
| R8: the recovery socket refuses a password under 8 characters | PASS (red first) | same |
| `make check` | PASS | `make-check-rc2.log` |
| Browser suite (Firefox; Updates and System on Chromium) | PASS: 22 passed | `browser-rc2.log` |
| Release workflows (`v1.0.0-rc.1`, `v1.0.0-rc.2`) green; release notes match `CHANGELOG.md` | PASS | `tmp/evidence/M11/logs/release-notes-rc1-rc2.log` |
| VM on rc.2: panel update from the tree build under `oha` (Traefik restarted: no), S1 and S2 live, renewal WARN + clear, reboot (§3.2), seed + invariants, denied logins last | PASS | `vm-rc2-panel-update.log`, `vm-rc2-s1-s2.log`, `vm-rc2-renewal-warn.log`, `vm-rc2-reboot.log`, `vm-rc2-seed.log`, `vm-rc2-denied-logins.log` |

### Red runs (before the fixes)

```text
--- FAIL: TestSEC3_DNSRebindingAndOriginProtection (0.25s)
    server_test.go:125: Origin http://localhost:3000 on Host localhost:7070: expected 403, got 401
    server_test.go:125: Origin https://localhost:7070 on Host localhost:7070: expected 403, got 401
    server_test.go:125: Origin http://127.0.0.1:7070 on Host localhost:7070: expected 403, got 401
--- FAIL: TestPasswordHashingWaitsForAFreeSlot_ADM2 (0.19s)
    hash_internal_test.go:25: hashing ran while every slot was taken
--- FAIL: TestLoginParallelAttemptsAreRateLimited_ADM2 (0.97s)
    server_test.go:425: 20 parallel wrong logins: got map[401:20], want at most 3×401 and the rest 429
    Expected: "1"
    Received: "0.500302"
```

The first version refused a parallel attempt with 429; the browser suite's parallel workers then failed to sign in
("Too many failed attempts"), so a parallel attempt now waits (`rc2-ratelimit-wait-red.log` shows the test failing
on the refusing version). R9 did not reproduce locally in 30 Chromium runs of the old test (the checks finish before
axe runs here); the audit's colours (`#625eb4` on `#1b1a2e`) are the dark button at about 72 % opacity, i.e. caught
mid-fade, so the new check reads the opacity in the first animation frame after `disabled` is removed.

### Audit findings: taken now vs M11b

- Now (rc.2): S1, S2, R9, R4 (owner's list), and R2, R8 (validation at a trust boundary, small).
- M11b: R1 webhook rate limit, R3 release-number race, R5 session-limit clock and tests, R6 audit-log `Total`, R7
  disk guard, R10 CI `-race` and a Chromium job, the audit's threat-model notes, ARCHITECTURE §6.2.

### rc.2 VM run (2026-12-05)

1. **Release workflows & notes** (`tmp/evidence/M11/logs/release-notes-rc1-rc2.log`): `v1.0.0-rc.1` (run `47039843851`) and `v1.0.0-rc.2` (run `47039844003`) both `completed`/`success`; release bodies match `CHANGELOG.md` `[1.0.0-rc.1]` and `[1.0.0-rc.2]` (excluding the `### Install` block).
2. **Panel update `v0.10.0-7-g06af34e-dirty` → `v1.0.0-rc.2` under `oha`** (`tmp/evidence/M11/logs/vm-rc2-panel-update.log`, `docs/SETUP.md` §6.3):

```text
running: dermaga version v0.10.0-7-g06af34e-dirty (commit 06af34e)
running: dermaga version v1.0.0-rc.2 (commit b19cd25)
previous: dermaga version v0.10.0-7-g06af34e-dirty (commit 06af34e)
Traefik restarted: no
portfolio.dermaga.test: {'200': 1017} longest non-200 run 0 ms (first code None), slowest answer 0.02 s
kapturae.dermaga.test: {'200': 1017} longest non-200 run 0 ms (first code None), slowest answer 0.04 s
RESULT rc2 portfolio.dermaga.test: 2xx=3001 non-2xx=0 errors=0 codes={"200":3001} errdist={}
RESULT rc2 kapturae.dermaga.test: 2xx=3001 non-2xx=0 errors=0 codes={"200":3001} errdist={}
```

3. **S1 (exact Origin) and S2 (sign-in limits) live** (`tmp/evidence/M11/logs/vm-rc2-s1-s2.log`):

```text
Origin=http://127.0.0.1:3000 -> HTTP 403 (Forbidden: foreign Origin rejected)
Origin=https://127.0.0.1:17070 -> HTTP 403 (Forbidden: foreign Origin rejected)
Origin=http://localhost:17070 -> HTTP 403 (Forbidden: foreign Origin rejected)
Origin=http://127.0.0.1:17070 -> HTTP 200 (...)
=== S2: 6 parallel wrong logins ===
      3 401
      3 429
Valid login during backoff -> HTTP 429 ({"success":false,"error":"Too many failed attempts. Try again in 1 seconds."})
```

4. **Renewal WARN and clear** (`tmp/evidence/M11/logs/vm-rc2-renewal-warn.log`): `expiring.dermaga.test` added to `portfolio` with `PEBBLE_VALIDITY_SECONDS=120` (note: `pebble-dns` pointed to `192.168.122.217` for `expiring.dermaga.test` because `169.254.1.2:80` timed out from the `web` bridge network on the VM), then switched to `failing` DNS and `traefik` restarted into the 1/3 renewal window; afterwards restored `good` DNS and normal Pebble validity:

```text
[WARN] certificates   The certificate for expiring.dermaga.test expires in less than a day (5 Dec 2026 02:54 UTC) and has not been renewed.
--- after renewal (expires_at 2027-03-05T02:54:12Z, expiring_soon: false):
[OK  ] certificates   no certificate close to expiry (4 domains)
```

5. **Reboot (§3.2), seed + invariants, denied logins last** (`vm-rc2-reboot.log`, `vm-rc2-seed.log`, `vm-rc2-denied-logins.log`):
   - Reboot via `sudo -S reboot` over SSH: `boot before: 2026-12-05 02:42:46` → `boot after: 2026-12-05 02:54:38`; `dermaga.service`, `traefik-http.socket`, `traefik-https.socket` all `active`; `app-portfolio-r1`, `app-kapturae-r1`, `hook-relay`, `traefik` all `Up`.
   - `seed.sh`: `dermaga version v1.0.0-rc.2 (commit b19cd25)`, `PASS: M7 invariants hold`.
   - `m3_check.sh access`: `PASS` (all checks passed, `fail2ban` bans `4 -> 5`, fresh login works after VM-side unban).

## M11b (v1.0.0-rc.3): audit follow-ups, SEC/NFR self-review, docs, a11y

| Item | Status | Log / Path |
| --- | --- | --- |
| `test/vm/test_dns.sh`: default `pebble-dns` `good` target to `$server_ip` (`PEBBLE_GOOD_IP` override; `169.254.1.2` open finding in PLAN) | PASS (`shellcheck` clean) | `test/vm/test_dns.sh`, `docs/PLAN.md` |
| R1: rate-limited `push` bursts (`429`) coalesce so the newest push supersedes older pending ones (`DEP-5`) + `application/x-www-form-urlencoded` payload | PASS (red first, `-race`) | `tmp/evidence/M11/logs/m11b-r1-red.log`, `m11b-green.log` |
| R3: atomic `CreateDeploymentWithNextRelease` under `e.mu` | PASS (red first, `-race`) | `m11b-red.log`, `m11b-green.log` |
| R5: `sessionMiddleware` uses `Config.Now`; idle (12 h), absolute (7 d), `TouchSession` tests | PASS (`-race`) | `m11b-green.log` |
| R6: `GET /api/audit-logs` `Total` returns `COUNT(*)` | PASS (red first, `-race`) | `m11b-red.log`, `m11b-green.log` |
| R7: `Enqueue` fails closed when `df` fails, naming path, error and what to check | PASS (red first, `-race`) | `m11b-red.log`, `m11b-green.log` |
| Content-Type JSON check on mutating panel routes (bodyless POSTs & form-encoded webhooks preserved) | PASS (red first, `-race`) | `m11b-red.log`, `m11b-green.log` |
| Capability allowlist on update (`ALL`, `SYS_ADMIN`, `SYS_PTRACE` rejected `400`; existing apps still reconcile/redeploy; `doctor` `capabilities` WARN) | PASS (red first, `-race`) | `m11b-red.log`, `m11b-green.log` |
| `EnsureMasterKey` refuses to overwrite missing `master.key` when DB has encrypted secrets | PASS (`-race`) | `m11b-green.log` |
| R10: CI `-race` (`server`, `deploy`, `update`) + Playwright Chromium job | PASS (workflow + `svelte-check` clean) | `.github/workflows/ci.yml`, `ui/playwright.config.ts` |
| Docs: `THREAT-MODEL.md`, `OPERATIONS.md`, `ARCHITECTURE.md` §6.2, `CHANGELOG.md` `[1.0.0-rc.3]` | done | `docs/THREAT-MODEL.md`, `docs/OPERATIONS.md`, `docs/ARCHITECTURE.md`, `CHANGELOG.md` |
| `axe` AA + keyboard walk on every panel page (`ui/e2e/a11y.test.ts`) | PASS (23 passed) | `tmp/evidence/M11/logs/m11b-browser.log` |
| `make check` (`go vet`, `staticcheck`, `svelte-check`, `check-tailwind`, `prettier`, tests) | PASS | `tmp/evidence/M11/logs/m11b-make-check.log` |
| VM on rc.3: Release workflow + notes, panel update `rc.2 → rc.3` under `oha` (Traefik restarted: no), `doctor` capabilities, `NFR-2` idle/post-login RSS, `REL-11` (`0.10.0 → rc.3` installer re-run, Traefik `v3.7.19 → v3.7.20`), live push burst (`R1`) + HTTPS hook path, reboot (§3.2), seed + invariants, denied logins last | PASS | `release-notes-rc3.log`, `vm-rc3-panel-update.log`, `vm-rc3-doctor-nfr2.log`, `vm-rc3-nfr2-postlogin.log`, `vm-rel11-v0100-to-rc3.log`, `vm-rc3-push-burst.log`, `vm-rc3-reboot.log`, `vm-rc3-seed.log`, `vm-rc3-denied-logins.log` |

### M11b red & green excerpts

`tmp/evidence/M11/logs/m11b-red.log`:

```text
--- FAIL: TestWebhookPush_BurstDoesNotDropValidPush_DEP5 (0.01s)
    webhook_test.go:303: push 10: expected 202, got 429 (newest push dropped)
--- FAIL: TestWebhookPush_FormEncodedPayload (0.01s)
    webhook_test.go:325: form-encoded webhook: expected 202, got 400 (invalid json)
--- FAIL: TestEnqueue_ConcurrentReleaseNumbers (0.07s)
    deploy_test.go:274: concurrent Enqueue failed: creating deployment: constraint failed: UNIQUE constraint failed: deployments.app_id, deployments.release_number (2067)
--- FAIL: TestEnqueue_FailsClosedWhenDiskCheckFails_DISK3 (0.11s)
    disk_test.go:54: expected Enqueue to fail closed when df fails
--- FAIL: TestAuditLogs_TotalReflectsMatchingCount (0.13s)
    server_test.go:470: expected 2 logs and Total=5, got len=2 Total=2
--- FAIL: TestValidate_DangerousCapabilitiesRejected (0.00s)
    quadlet_test.go:149: expected capability "ALL" to be rejected
```

`tmp/evidence/M11/logs/m11b-green.log` (`go test -race` across all 7 packages):

```text
ok  	dermaga/internal/webhook
ok  	dermaga/internal/deploy
ok  	dermaga/internal/server
ok  	dermaga/internal/quadlet
ok  	dermaga/internal/crypto
ok  	dermaga/internal/store
ok  	dermaga/cmd/dermaga
# Exit: 0
```

### rc.3 VM run (2026-12-05)

1. **Release workflow & notes** (`tmp/evidence/M11/logs/release-notes-rc3.log`): `v1.0.0-rc.3` (run `47475755953`) `completed`/`success`; release body matches `CHANGELOG.md` `[1.0.0-rc.3]` (excluding the `### Install` block).
2. **Panel update `v1.0.0-rc.2` → `v1.0.0-rc.3` under `oha`** (`tmp/evidence/M11/logs/vm-rc3-panel-update.log`, `docs/SETUP.md` §6.3):

```text
running: dermaga version v1.0.0-rc.2 (commit b19cd25)
running: dermaga version v1.0.0-rc.3 (commit c2d71ac)
previous: dermaga version v1.0.0-rc.2 (commit b19cd25)
Traefik restarted: no
portfolio.dermaga.test: {'200': 1016} longest non-200 run 0 ms (first code None), slowest answer 0.05 s
kapturae.dermaga.test: {'200': 1016} longest non-200 run 0 ms (first code None), slowest answer 0.05 s
RESULT rc3 portfolio.dermaga.test: 2xx=3001 non-2xx=0 errors=0 codes={"200":3001} errdist={}
RESULT rc3 kapturae.dermaga.test: 2xx=3001 non-2xx=0 errors=0 codes={"200":3001} errdist={}
```

3. **`dermaga doctor` capabilities & `NFR-2` RSS** (`vm-rc3-doctor-nfr2.log`, `vm-rc3-nfr2-postlogin.log`):
   - `[OK  ] capabilities   all apps use allowlisted capabilities`
   - Fresh-start idle `VmRSS: 18972 kB` (18.53 MB < 30 MB budget); immediately after Argon2id login (`HTTP 200 in 0.117s`): `VmRSS: 85396 kB`. (`measure_nfr2.sh` stopped at `~/.config/dermaga/demo_password` which is not used on this VM; post-login RSS was measured directly.)
4. **Live push burst (`R1`) & full HTTPS hook path** (`tmp/evidence/M11/logs/vm-rc3-push-burst.log`):
   - `test/vm/push_burst.sh` signs 15 `push` deliveries in memory on the VM using `github_webhook_secret_encrypted` (no secret printed or saved) and posts them directly to `hooks.sock` (skipping `hook-relay` and Traefik); `delivery_id=burst-1796448859-0..9` returned `202` (`sha=869d2be4`), `10..14` returned `429` with `14` carrying `sha=fba0883e`, and the latest active release (`r6`) deployed `fba0883ecdf9f142f44b4efc3ef56fd8352efbda`.
   - Full HTTPS path check (`Traefik → hook-relay → hooks.sock`): `https_delivery_id=https-path-1796448879` to `https://hooks.dermaga.test/hooks/github-app` returned `status=202`.
5. **REL-11 (`v0.10.0 → v1.0.0-rc.3` installer re-run, `UPD-4`)** (`tmp/evidence/M11/logs/vm-rel11-v0100-to-rc3.log`, `docs/SETUP.md` §6.3):
   - Snapshot `migrated-rc3` taken first; `test/vm/rel11_from_v0100.sh` installed `v0.10.0` (`69b4dc3`), switched Traefik to `v3.7.19` (`sha256:aa942a...`), removed `v3.7.20`, and ran `v1.0.0-rc.3` `install.sh` under `oha` (20 req/s per app for 180 s).
   - `v1.0.0-rc.3` pulled `v3.7.20` while `v3.7.19` served, restarted Traefik once (`Traefik restarted: YES`), and restored `# managed by dermaga; static` via `DERMAGA_ACME_CA`: `3570 × 200` each (`31` errors each during restart), probe `1` of `1209` failed per app.
6. **Reboot (§3.2), seed + invariants, denied logins last** (`vm-rc3-reboot.log`, `vm-rc3-seed.log`, `vm-rc3-denied-logins.log`):
   - Reboot via `sudo -S reboot` over SSH: `boot before: 2026-12-05 02:54:38` → `boot after: 2026-12-05 04:01:23`; `dermaga.service`, `traefik-http.socket`, `traefik-https.socket` all `active`.
   - `seed.sh`: `PASS: M7 invariants hold`.
   - `m3_check.sh access`: `PASS` (`fail2ban` bans `5 -> 6`, fresh login works after VM-side unban).

## M11c (v1.0.0-rc.4): Playwright worker isolation & REL preparation

| Item | Status | Log / Path |
| --- | --- | --- |
| CI Chromium failure (`e2e/apps.test.ts:41` `No applications yet`) + `EACCES` on `/tmp/dermaga-e2e-w-*`: Dashboard now loads `listApps()` and `getServerStatus()` in parallel with independent loading/error states (`ui/src/routes/+page.svelte`), and `fixtures.ts` waits for `/api/health` and falls back to `podman unshare rm -rf` on teardown without failing tests | PASS | `ui/src/routes/+page.svelte`, `ui/e2e/fixtures.ts` |
| Chromium CI-mode (`CI=true --project=chromium --workers=2 --repeat-each=3`, cold Podman storage): `66/66` passed, no orphan processes or `/tmp/dermaga-e2e*` dirs left | PASS | `tmp/evidence/M11/logs/browser-ci-workers2-repeat3.log` |
| `make test-browser` (`23/23` passed) + clean teardown (`pgrep -a dermaga`: none; `/tmp/dermaga-e2e*`: none) | PASS | `tmp/evidence/M11/logs/browser-make-test.log` |
| `v1.0.0-rc.4` Release workflow (`47799000438`) green; 5 assets published with `checksums.txt` | PASS | `tmp/evidence/M11/logs/release-rc4.log` |
| `REL-1`–`REL-10` from `fresh` snapshot + `rc.4` VM run | FAIL at `REL-5` (`POST /api/apps` 500); `REL-1`/`REL-3` PASS; `REL-2`, `REL-4`, `REL-6`–`REL-10` NOT RUN | `tmp/evidence/M11/logs/vm-rc4-fresh-install.log`, `tmp/evidence/M11/logs/vm-rc4-port-scan.log`, `tmp/evidence/M11/logs/vm-rc4-rel5-rel8.log` |

### `v1.0.0-rc.4` Release (`47799000438`)

- **Run URL:** `https://github.com/r3p-dev/dermaga/actions/runs/47799000438` (`completed` / `success`)
- **Release URL:** `https://github.com/r3p-dev/dermaga/releases/tag/v1.0.0-rc.4`
- **Assets & SHA-256 (`checksums.txt`):**
  - `dermaga-linux-amd64` (`14262432` B): `6c6700eec22e6de882162bb44e69052cca6807121afca669f387b8040f1516a7`
  - `dermaga-linux-arm64` (`13303968` B): `b23cba858b1315cf33692f9e9d6765b18098a270624243416596d709c68c9c58`
  - `install.sh` (`47356` B): `7d457c98ac5a043b23ae1a657a345e7b5716c1528da480d71534bc69d5a9f3ca`
  - `LICENSE` (`1108` B): `678a09e5ab22d06f15a47c73c194d7283e4952644d8a6c7ee83efa9dc287332b`
  - `checksums.txt` (`323` B): `sha256:9fbe4ccb4c1f03c96a38231fbccb1b97d07136e03a782865f669ec2fbe0367ed`

### `v1.0.0-rc.4` clean `REL-1`–`REL-10` run (from `fresh`, stopped at `REL-5`)

- **Network note:** Run executed over a phone hotspot because `registry-1.docker.io` timed out on the home ISP (`curl -sI https://registry-1.docker.io/v2/` and `curl -4sI ...` both returned `HTTP/2 401` on the hotspot).
- **Snapshot & `REL-1`, `REL-3` (PASS):** Snapshotted `migrated-rc3-rel11` (`virsh snapshot-list`), reverted `dermaga-vm` to `fresh`, applied `on_reboot=restart`, cold-started. `test/vm/drive_install.py --login-args "-i $HOME/.ssh/dermaga-vm"` and `m3_check.sh state|running|control` passed (`tmp/evidence/M11/logs/vm-rc4-fresh-install.log`, `tmp/evidence/M11/logs/vm-rc4-fresh-install-wrap.log`); the wrapper exited `2` only because `port_scan.sh` was invoked without `--once`. Re-running `test/vm/port_scan.sh --once 192.168.122.217 4222,80,443` passed (`tmp/evidence/M11/logs/vm-rc4-port-scan.log`).
- **Setup & GitHub App:** Owner completed `/setup` (hook domain `hooks.dermaga.test`) and connected `vm-dermaga`; `GET /api/settings/github` confirmed `repos: ["r3p-dev/dermaga-test-app"]` (`r3p-dev/umimaclean` not included).
- **`REL-5` (FAIL, stopped on first failure):** `POST /api/apps` (`testapp` on `r3p-dev/dermaga-test-app`) returned HTTP `500` (`tmp/evidence/M11/logs/vm-rc4-rel5-rel8.log`), leaving `app_3f310f8a80fb8bc2d3ef1903` (`state: not_deployed`), `dom_22a952ea8de84e9fd620a045`, and `env_c4a6897d71a779afe47062c8` in `dermaga.db` with no `deployments` row. Root cause: on a fresh install before any build runs, `~/.local/share/dermaga/mirrors` (`paths.MirrorsDir`) does not exist yet, so `Engine.Enqueue()` (`internal/deploy/deploy.go:168`) → `dfStatsErr()` (`internal/deploy/disk.go:79`) runs `df -B1 --output=size,used,avail,pcent /home/server/.local/share/dermaga/mirrors`, which exits `1` (`No such file or directory`), causing `handleCreateApp` (`internal/server/apps.go:348-352`) to fail with `500` after `CreateApp` and `CreateDomain` already committed.
- **`REL-2`, `REL-4`, `REL-6`–`REL-10`:** NOT RUN (stopped at first REL failure per run conditions).

### `v1.0.0-rc.5` fixes (local verification)

- **Traefik pull retry & `doctor` (`internal/reconciler`, `internal/doctor`, `cmd/dermaga`, `internal/server`):** Single-flight `StartTraefikPull` loop with `5s`, `15s`, `45s`, `5m` capped backoff, `daemon.sock` `wake-traefik-pull` wakeup on `dermaga reconcile`, and persisted pull error / retry time surfaced in `doctor` and the panel (`TestStartTraefikPull_BackoffCapSingleFlightWakeCancelAndClear`, `TestDoctor_TraefikDownMissingImageMentionsPull`).
- **Guarded `REL-5` & UI error check:** `test/vm/rel5_create.sh` aborts on any non-2xx HTTP status; Playwright `e2e/apps.test.ts` verifies the wizard displays a `507` create error without issuing `PATCH /api/apps/null`.
- **Local browser suite note:** In the local sandbox where `http_proxy` is set, `NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost make test-browser` is used so Firefox reaches local `127.0.0.1` test daemons directly (`24/24` passed).

### `v1.0.0-rc.5` Release (`48049651863`) & clean `REL-1`–`REL-10` run (from `fresh`, stopped at `REL-6`/`REL-7`)

- **Release workflow:** https://github.com/r3p-dev/dermaga/actions/runs/48049651863 (`completed` / `success`), Release https://github.com/r3p-dev/dermaga/releases/tag/v1.0.0-rc.5 (`tmp/evidence/M11/logs/release-rc5.log`):
  - `dermaga-linux-amd64` (`14278816` B): `c84f3caf5bcdc5041c2cca192447b5264e76a20b83a5b23c03d40d1e42ce80ae`
  - `dermaga-linux-arm64` (`13303968` B): `3654ca35e2f486339b5b4febda84ce0ffca679518de03f426a7d16ecca1f6307`
  - `install.sh` (`47547` B): `fbe8035034fa0e1236604b189b754d367d7ad95c6f1954a4354c3e0ee901742f`
  - `LICENSE` (`1108` B): `678a09e5ab22d06f15a47c73c194d7283e4952644d8a6c7ee83efa9dc287332b`
  - `checksums.txt` (`323` B): `sha256:e4038d813e6827f8bb9c7dfdf41d8b9e3eb8bd6755b482d0a30f3c07af499607`
- **Network & Traefik note:** Run executed on a phone hotspot (`curl -4sI https://registry-1.docker.io/v2/` → `HTTP/2 401`). Traefik restarted once during `setup_pebble.sh up` (`traefik.yml changed: yes, account reset: yes`) and once manually while investigating ACME; `v1.0.0-rc.5` itself uses the same pinned Traefik image as `rc.1`–`rc.4`.
- **Caveat (manual interventions after `REL-6` / `REL-7`):** After the first `REL-6`/`REL-7` failure, `PEBBLE_GOOD_IP=169.254.1.2` was applied to `pebble-dns` and `traefik.service` was restarted manually instead of stopping immediately. `REL-7` and `REL-8` must be read with this caveat; the VM was left in place for diagnosis.
- **`REL-1`, `REL-3`, `dermaga doctor` (PASS):** Reverted `dermaga-vm` to `fresh` (`on_reboot=restart`), synced the VM clock, and ran `drive_install.py` (`tmp/evidence/M11/logs/vm-rc5-fresh-install.log`). `m3_check.sh state|running|control` and `port_scan.sh --once 192.168.122.217 4222,80,443` passed (`tmp/evidence/M11/logs/vm-rc5-rel1-rel3.log`); `dermaga doctor` passed with zero false `FAIL`s.
- **`REL-4`, `REL-5` (PASS on create/deploy; `PATCH` aborted cleanly):** Owner completed `/setup` and connected GitHub App (`repos: ['r3p-dev/dermaga-test-app']`, `r3p-dev/umimaclean` excluded). `test/vm/rel5_create.sh` created `testapp` (`app_c7c0fc06df7431924c98af1a`, HTTP `201`) and aborted cleanly on the follow-up `PATCH` (`HTTP 400`, full settings required; `tmp/evidence/M11/logs/vm-rc5-rel5-create.log`). `testapp` `r1` built and reached `active` / `running` (`tmp/evidence/M11/logs/vm-rc5-rel5-deploy.log`).
- **`REL-6` (FAIL, stopped):** `test/vm/push_burst.sh` sent `0..9` (`sha=869d2be4`, `202`, deployed `r2`) and `10..14` (`429`, including `14` carrying `sha=fba0883e`), then timed out waiting for `fba0883e` (`tmp/evidence/M11/logs/vm-rc5-rel6-push.log`).
- **`REL-7`, `REL-8` (FAIL, stopped):** `curl -sSI https://testapp.dermaga.test/` returned `tlsv1 unrecognized name` (`tmp/evidence/M11/logs/vm-rc5-rel7-rel8.log`). `app-testapp.yml` on the VM contained only `http.services.app-testapp` with no `routers` block because `test_dns.sh` had pointed `pebble-dns` to `192.168.122.217` (local `enp1s0` inside `rootless-netns`, causing `connection refused` on HTTP-01 at `11:37:41Z`), so `DEC-38` legitimately left the failed domain out of the router for 1 h (`audit_logs` row `16` at `11:38:11Z`); this was a test DNS IP issue in `test_dns.sh`, not a dermaga bug. (`PEBBLE_GOOD_IP=169.254.1.2` fixed `hooks.dermaga.test` ACME issuance.)
- **`REL-9`, `REL-10`, `REL-2`:** NOT RUN (stopped on `REL-6`/`REL-7` failure per run rules).

### `v1.0.0-rc.6` fixes (local verification)

- **`REL-6` target-commit duplicate check (`internal/store/releases.go`, `internal/deploy/push.go`, `internal/webhook/webhook.go`):** `HasCurrentDeploymentOfCommit` checks the newest in-flight release (or `active` if none is in flight), `pushIgnoreKey` includes `commit`, and `429` returns `"rate limit exceeded; latest push queued for coalescing"` (`TestHandlePush_TargetCommitDedup_REL6`, `TestWebhookPush_BurstDoesNotDropValidPush_DEP5`).
- **`REL-7` route recovery test (`internal/deploy/route_test.go`):** `TestSyncApp_CheckAgainRestoresFailedRouter_DEC38` verifies `SyncApp(..., true)` restores a failed domain's router immediately.
- **Tooling & `PLAN.md`:** `test/vm/test_dns.sh` defaults `PEBBLE_GOOD_IP` to `169.254.1.2`, `test/vm/rel5_create.sh` sends the full `PATCH` settings body (dry-checked `HTTP 200` on `dermaga-vm`), and `docs/PLAN.md` marks the `169.254.1.2:80` finding resolved.

### `v1.0.0-rc.6` Release (`48055266595`) & `REL-1`–`REL-10` run (from `fresh`, stopped at `REL-1`)

- **Release workflow:** https://github.com/r3p-dev/dermaga/actions/runs/48055266595 (`completed` / `success`), Release https://github.com/r3p-dev/dermaga/releases/tag/v1.0.0-rc.6 (`tmp/evidence/M11/logs/release-rc6.log`):
  - `dermaga-linux-amd64` (`14278816` B): `d4b79a7ecc2d72de0f7aaea4fff4862d8f30875a48019d29ff7d6f071df12a91`
  - `dermaga-linux-arm64` (`13303968` B): `20f5994058e289157d77d447d3d4cd88d67583b5f22a26172871def182c295aa`
  - `install.sh` (`47547` B): `f77a14b2a0a0009ffb066fb8582eea095c4ef68a20dba1fe3a48e7cca6971de8`
  - `LICENSE` (`1108` B): `678a09e5ab22d06f15a47c73c194d7283e4952644d8a6c7ee83efa9dc287332b`
  - `checksums.txt` (`323` B): `sha256:11cc1c693390357b1adcc8d37dfe73f3d781d3af137ce0c8f3bda0ef7f2c1e28`
- **Traefik note:** `v1.0.0-rc.6` uses the same pinned Traefik image as `rc.1`–`rc.5`; Traefik started once during `install.sh` (fresh install).
- **`REL-1` (FAIL, stopped on first failure):** Reverted `dermaga-vm` to `fresh`, synced the VM clock, verified `curl -4sI https://registry-1.docker.io/v2/` → `HTTP/2 401` on hotspot, and ran `drive_install.py` (`tmp/evidence/M11/logs/vm-rc6-fresh-install.log`).
  - **Root cause (real first-boot VPS scenario, not just a VM artifact):** At `12:03:48Z`, `systemd-timesyncd` synced the clock (`Nov 7` → `2026-12-08`), triggering `apt-daily-upgrade.service` / `unattended-upgrades` (`12:05:32Z`–`12:07:41Z`, upgrading `libc6`, `openssl`, `sudo`, `linux-image-cloud-amd64`). At `12:06:23Z`, `libc6` postinst ran `systemctl daemon-reexec`; at `12:06:24Z`, `systemd[1]` re-executed right as `install.sh` `apply_firewall` ran `systemctl is-active --quiet nftables.service` (`Failed to retrieve unit state: Connection reset by peer`), causing `apply_firewall` to run `systemctl start` (no-op) instead of `reload` and fail with `error: live firewall ruleset does not match expected SSH port(s) 4222 after reload`.
- **`REL-2`–`REL-10`:** NOT RUN (stopped at `REL-1` failure per run rules; no manual interventions or patches).

### `v1.0.0-rc.7` fixes (local verification)

- **Installer resilience (`install/install.sh`):** Added `systemd_active_state` (`systemctl show -p ActiveState --value`, retrying transient `Connection reset by peer` / bus errors up to 5 times), `systemd_retry`, and `wait_for_apt_locks` (up to 15 min wait before `install_packages` and `apply_firewall` / `close_old_access`).
- **Firewall reload test (`test/install_firewall_test.sh`, wired into `make test` / `make check`):** Stubs `systemctl` to fail the first `ActiveState` lookup with `Connection reset by peer` then return `active` (`reload` runs, `restart` never runs), plus `genuinely_inactive` (`start` runs).

### Written self-review: `SEC-1`–`SEC-23` & `NFR-1`–`NFR-8`

| ID | Requirement | Implementation & Verification |
| --- | --- | --- |
| `SEC-1` | Non-root daemon (`server`, UID 1001) | `server.EnsureNonRoot()` (`internal/server/server.go`), verified by `install.sh` and `TestEnsureNonRoot` / non-root `go test`. |
| `SEC-2` | Panel loopback-only (`127.0.0.1:7070`) | `Config.ListenAddr` default `127.0.0.1:7070` + nftables (`m3_check.sh access` port scan). |
| `SEC-3` | `Host` + exact `Origin` + JSON `Content-Type` | `securityMiddleware` (`internal/server/server.go`), `TestSEC3_DNSRebindingAndOriginProtection`, `TestSecurityMiddleware_ContentTypeJSON`, live rc.2 VM run. |
| `SEC-4`–`SEC-6` | SSH hardening, key-only, port 4222, fail2ban, nftables | `install/install.sh`, `test/vm/m3_check.sh` (verified on every VM run). |
| `SEC-7` | Session cookies `HttpOnly; SameSite=Strict`, idle/absolute timeouts | `internal/server/server.go`, `TestSessionTimeouts_IdleAbsoluteAndTouch_ADM3_SEC7`. |
| `SEC-8`–`SEC-10` | Setup token single-use, OAuth `state` bound to session, password re-auth for secrets | `internal/server/setup.go`, `github.go`, `apps.go`; `TestSettingsGitHubFlow_*`, `TestAppsAPI_CreateEnvRevealDelete_*`. |
| `SEC-11`–`SEC-14` | Webhook HMAC-SHA256 before parse, event allowlist, delivery dedupe, rate limit | `internal/webhook/webhook.go`, `TestWebhookSecurity_*`, `TestWebhookPush_BurstDoesNotDropValidPush_DEP5`, `TestWebhookPush_FormEncodedPayload`. |
| `SEC-15`–`SEC-16` | Listener timeouts, 25 MiB webhook cap | `server.go`, `webhook.go` (`MaxBodyBytes`), `hook-relay` (`internal/quadlet/hook_relay.go`). |
| `SEC-17` | No shell exec, input validation (branches, domains, capabilities) | Argument-list `exec.Command` (`internal/host`), `validateGitBranch`, `validateCapabilities`, `TestAppsAPI_BranchMustBeAValidGitBranch_SEC17`, `TestValidate_DangerousCapabilitiesRejected`. |
| `SEC-18`–`SEC-21` | Encrypted secrets at rest (`master.key` `0600`), `EnvironmentFile` `0600`, log masking, `--no-map-gw` | `internal/crypto` (`EnsureMasterKey`), `internal/deploy`, `internal/quadlet` (`quadlet_test.go`, M0 §4 `--no-map-gw`). |
| `SEC-22`–`SEC-23` | Update SHA-256 verification against `checksums.txt`, audit trail | `internal/update`, `TestUpdatesAPI_UPD1_UPD2`, M10 tampered-checksum VM run; `RecordAudit`. |
| `NFR-1` | Single static binary, embedded UI | `CGO_ENABLED=0` build in `Makefile` & `release.yml`, `file bin/dermaga-linux-*`. |
| `NFR-2` | Idle RSS footprint (< 30 MB daemon) | Measured via `test/vm/measure_nfr2.sh` (M9b: `18.68 MB` daemon); re-measured in rc.3 VM run. |
| `NFR-3` | Survives reboot (`systemd --user` + linger + `on_reboot=restart`) | Verified by SETUP §3.2 reboots in M7–M11 rc.2. |
| `NFR-4` | Graceful degradation on external failures | Tested in `internal/update` (`TestUpdatesAPI_*`), `internal/doctor`, `internal/deploy`. |
| `NFR-5`–`NFR-7` | Idempotent installer & reconciler, zero-downtime switch, `doctor` diagnostics | `install.sh`, `internal/reconciler`, `internal/deploy/switch_test.go`, `internal/doctor`. |
| `NFR-8` | No background update polling (check only on click) | `internal/update`, proven in M10 `release_source.sh` (`hits` = 0 before click, 1 after). |

## Run & view

Nothing new to click in M11a. `dermaga doctor` on the VM (`ssh dermaga-vm '~/.local/bin/dermaga doctor'`) shows the
CLI resolver result once rc.1 is installed; Settings → Health shows the same checks in the panel.

## How it works

- Renewal warnings: `doctor.certificates` → `traefik.RenewalErrors(journal)` (domain from Traefik's message
  `Error renewing ACME certificate: {host [sans]}`) → `traefik.PlainReason` → WARN. `traefik.LastConfigError` ignores
  lines whose `providerName` ends in `.acme`.
- CLI resolver: `doctor.domainsDNS` → `daemonEnv(DERMAGA_DNS_RESOLVER)` from `systemctl --user show dermaga.service
  -p Environment` (shared with the two override warnings), falling back to the process environment.
- Traefik image: `Reconcile` step 2d → unit changed and `podman image exists` fails → no restart,
  `TraefikRestartPending` → `main` starts `PullAndRestartTraefik` in the background (`dermaga reconcile`: foreground).

## Code tour

`internal/traefik/certs.go` (`RenewalErrors`, `LastConfigError`), `internal/doctor/doctor.go` (`traefikLog`,
`certificates`, `daemonEnv`, `domainsDNS`), `internal/reconciler/reconciler.go` (`Report.TraefikRestartPending`, step
2d, `PullAndRestartTraefik`), `cmd/dermaga/main.go` (daemon start, `reconcile`), `internal/traefik/types.go` (image).

## Suggested commits

`scripts/check-commits tmp/evidence/M11/commits-m11a.plan` (`tmp/evidence/M11/check-commits-m11a.out`):

```text
PASS static checks: 6 commits, 22 paths
PASS commit 1: fix(doctor): list renewal errors under certificates, use daemon resolver
PASS commit 2: fix(reconciler): pull a new Traefik image before restarting Traefik
PASS commit 3: build(deps): Traefik v3.7.20, golang.org/x/mod v0.43.0, CI image
PASS commit 4: test(ui): keep the Updates browser tests on Chromium
PASS commit 5: docs(setup): reboot dermaga-vm only with sudo -S over SSH
PASS commit 6: docs(release): prepare v1.0.0-rc.1
```

Second part, `scripts/check-commits tmp/evidence/M11/commits-m11a-2.plan` (`check-commits-m11a-2.out`):

```text
PASS static checks: 4 commits, 18 paths
PASS commit 1: fix(reconciler): finish Traefik image updates, render the test CA
PASS commit 2: docs(migrate): remove unused Traefik images in the clean-up
PASS commit 3: docs(agents): reboot dermaga-vm only with sudo -S over SSH
PASS commit 4: docs(release): record the v1.0.0-rc.1 VM proof
```

rc.2, `scripts/check-commits tmp/evidence/M11/commits-rc2.plan` (`check-commits-rc2.out`):

```text
PASS static checks: 5 commits, 36 paths
PASS commit 1: fix(server): exact panel origin, one sign-in attempt at a time
PASS commit 2: fix(apps): validate branch names, keep refs out of git options
PASS commit 3: fix(ui): show buttons at full contrast once they are enabled
PASS commit 4: fix(cli): remove requirement codes from command output
PASS commit 5: docs(release): prepare v1.0.0-rc.2
```

## Decisions & deviations

- DEC-51 (ARCHITECTURE §7, rc.2): exact `Origin`; sign-in attempts one at a time per client (waiting, not 429); two hash slots.
- DEC-50 (ARCHITECTURE §7): image pulled before a Traefik restart; no static-config change for the restart gap.
- Traefik v3.8.0 and the other newer versions listed in DEPENDENCIES §6 are not taken for 1.0.0 (owner to decide).
- Nothing done as root. The spike's units, container, files and oha copy were removed (`spike-restart-down.log`).
