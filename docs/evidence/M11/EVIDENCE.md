# Evidence: M11 (1.0.0) — Hardening and release

Commit under review: M11a local part on the working tree over `4a44637` (dirty: the changes below, not yet committed);
the VM checks before the tag used a build of that tree, labelled `v0.10.0-1-g4a44637-dirty`. Checkpoint: M11a, waiting
for the owner's review before `v1.0.0-rc.1`.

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

**Finding (open question for the owner):** on `dermaga-vm`, `traefik.yml` has no dermaga marker since
`test/vm/setup_pebble.sh` pointed its ACME resolver at Pebble (DEC-44). dermaga then rewrites the files it owns
(the unit got v3.7.20 and `daemon-reload` ran) but never restarts Traefik, which kept the v3.7.19 container and would
switch only at the next reboot. An image change, and the new pull-before-restart path, therefore cannot be shown on the
VM as it is. The v3.7.20 image was already present (tagged `traefik:v3.7`, apparently vps-setup's image left by the
migration), so the pull did not run either. Restored afterwards: `v0.10.0` running, unit back on v3.7.19, Traefik not
restarted, `dermaga.previous` = `v0.10.0-rc.6` (from its release, checksum OK).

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

## Decisions & deviations

- DEC-50 (ARCHITECTURE §7): image pulled before a Traefik restart; no static-config change for the restart gap.
- Traefik v3.8.0 and the other newer versions listed in DEPENDENCIES §6 are not taken for 1.0.0 (owner to decide).
- Nothing done as root. The spike's units, container, files and oha copy were removed (`spike-restart-down.log`).
