# Evidence: M8 (0.8.0) — Domains, HTTPS, headers, middleware

Commit under review: `29a935e` = `v0.8.0-rc.1` (local part and VM run); the rc.2 fixes are local, in the
working tree on top of it (dirty), see § Findings. Checkpoint: **M8a** (domains and HTTPS).

## Spikes (before any code, owner request)

Throwaway Traefik (same image digest as the live one) socket-activated by a transient user socket on
`:18080`, throwaway Pebble 2.10.3 with real validation and `pebble-challtestsrv` 2.10.3 on podman network
`spk-m8`, files in `~/spike-m8`. Scripts: `tmp/evidence/M8/spike-*.sh`. Nothing touched the live Traefik,
its dynamic directory, the live Pebble or the Quadlet directory.

| Question | Status | Log file | Result |
| --- | --- | --- | --- |
| Traefik sees the real client IP through socket activation (owner gate for rate limit and allowlist) | PASS | `tmp/evidence/M8/logs/spike-clientip.log`, `spike-clientip-live.log` | see below |
| `redirectRegex` permanent status | PASS | `spike-misc-a.log` | GET 301, POST and HEAD 308 |
| `noop@internal` as a verify target in a file | PASS | `spike-misc-a.log` | 418 with the token; wrong token 404 (negative control) |
| Buffering with Traefik's read-only root | PASS | `spike-misc-a.log` | 1.5 MB passes (spills to the container tmpfs), 3 MB over a 2 MB limit gets 413 |
| Headers as `customResponseHeaders` equal `stsSeconds`/`contentTypeNosniff` | PASS | `spike-headers.log` | `IDENTICAL`; without the middleware: differs (negative control) |
| Pebble with real validation | PASS | `spike-acme-observe-2.log` | 90-day certificates when the A record is `host.containers.internal` (169.254.1.2); the VM's own IP is local inside the rootless netns (`connection refused`, `spike-up-b2.log`) |
| Traefik's ACME error log line and `acme.json` layout | PASS | `spike-acme-observe-2.log` | `"message":"Unable to obtain ACME certificate for domains"` with `domains` and `error`; `le.Certificates[].domain.main` + base64 PEM |
| ACME retry behaviour | PASS | `spike-acme-retry.log` | see below |
| bcrypt basic-auth cost (oha 50 req/s, 20 s, on the 2-vCPU VM) | PASS | `spike-bcrypt.log`, `spike-bcrypt-678.log` | Traefik CPU per request: none 1.3–1.5 ms, cost 5 3.8, 6 5.3, 7 8.9, 8 15.6, 10 19.0 ms (oha shares the VM, so rough); owner chose cost 5 + 12-character passwords (M8b) |
| Zero residue | PASS | `spike-down.log` | `leftovers: containers=0 networks=0 units=0 dir=no`; live Traefik, sockets and testapp (HTTPS 200) unchanged |

### spike-clientip.log / spike-clientip-live.log

The workstation cannot reach `:18080` (the VM firewall opens only SSH, 80 and 443), so the throwaway Traefik
was tested from the VM's own address, and the live Traefik's socket was inspected while the workstation held a
TLS connection to `:443`:

```text
== from the VM itself (192.168.122.217)
allow: 200
deny: 403
== Traefik access log: ClientHost per router
allow@file 192.168.122.217 200
deny@file 192.168.122.217 403
== ss on the VM (no sudo: only processes of user server are named)
0      0      [::ffff:192.168.122.217]:443 [::ffff:192.168.122.1]:40448 users:(("traefik",pid=5746,fd=12))
== negative control: same query with no client connected
0
```

### spike-acme-retry.log

```text
t0 04:32:27 {'bad.spike.test': 1, 'blocked.spike.test': 4, 'nodns.spike.test': 2}
t0+120s, no change 04:34:27 {'bad.spike.test': 1, 'blocked.spike.test': 4, 'nodns.spike.test': 2}
after writing an unrelated file (no certResolver) 04:34:47 {'bad.spike.test': 1, 'blocked.spike.test': 5, 'nodns.spike.test': 3}
after a second unrelated change 04:35:07 {'bad.spike.test': 2, 'blocked.spike.test': 7, 'nodns.spike.test': 4}
```

Traefik never retries a failed order by itself, but retries every failed domain on any dynamic config change:
the reason for the extended DNS gate (DEC-38).

## Acceptance criteria (M8a, local)

| Criterion (req ID) | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| APP-2, TLS-2, TLS-3: domain set API (roles, prefix, DNS gate for new domains, statuses, Check again), authentication on the 3 routes | PASS | `tmp/evidence/M8/logs/m8a-go-tests.log` | `TestDomainsAPI_APP2_TLS2_TLS3` |
| APP-2: refused sets (hook domain, another app's domain, wildcard, non-ASCII, injection, no dot, duplicate, two/no primary, bad role, bad prefix) leave the domains unchanged | PASS | same | `TestDomainsAPI_Validation_APP2` |
| APP-10: a route Traefik does not load restores the previous file, keeps the rows and returns Traefik's error (engine and API) | PASS | same | `TestApplyRoute_TraefikRejects_RestoresAndKeepsDB_APP10`, `TestDomainsAPI_TraefikRejects_APP10` |
| APP-10: a change is proven through the verify router before it is committed; refused while a release starts or switches | PASS | same | `TestApplyRoute_ProvenThenCommitted_APP10`, `TestApplyRoute_RefusedWhileSwitching` |
| TLS-2 (DEC-38): a domain with wrong DNS gets no router, rechecked only every 5 minutes or on Check again, routed once DNS passes | PASS | same | `TestSyncApp_DNSGate_DEC38` |
| DEC-38: failed order without certificate leaves the route, back after an hour or Check again; a domain with a certificate stays; older errors do not count again | PASS | same | `TestSyncApp_FailedOrderLeavesRoute_DEC38` |
| Upgrade: an outdated (0.7.0) route file is rewritten with proof; an up-to-date one is not | PASS | same | `TestSyncApp_RewritesOutdatedRoute` |
| A route that keeps failing is one Activity entry, logged again after a success | PASS | same | `TestSyncDomains_FailureLoggedOnce` |
| Migration 0006 from a 0005 database: existing domains stay routed | PASS | same | `TestStoreMigration0005To0006_DEC38`, `TestReplaceDomains_APP2` |
| TLS-3: `acme.json` and Traefik's real error lines (captured in the spike) read; plain reasons | PASS | same | `TestReadCertificates_TLS3`, `TestACMEErrors_TLS3` |
| TLS-4: below 1/6 of the lifetime is a warning (90 and 45 days), dashboard and doctor | PASS | same | `TestExpiringSoon_TLS4`, `TestDoctorCertificates_TLS4` |
| DEC-44: the resolver override asks only the configured server; doctor warns while it is set | PASS | same | `TestLookupFor_DEC44`, `TestDoctorDNSResolverOverride_DEC44` |
| DEC-39: one router per host; pending domains get no router, the pending primary still names the verify router; golden files | PASS | same | `TestTraefikGolden` (new `pending-domains.golden`, 10 updated), `TestStripPrefixOncePerPrefix` |
| M7 switch, rollback and recovery unchanged with the shared route builder | PASS | same | `TestRedeploy*`, `TestRollback*`, `TestReconcile*` (46 tests PASS, 0 FAIL) |
| Negative controls: 15 code mutations (12 for rc.1, 3 for the rc.2 fixes), each must make its test fail | PASS | `tmp/evidence/M8/logs/m8a-negative-controls.log` | see below |
| Browser: Domains tab (rows, record to create, failed reason and next try, add with www redirect and a field error, make primary, Traefik refusal, Check again, prefix error), dashboard warning, hook domain certificate; axe WCAG AA at 1280 and 375 in both themes | PASS | `tmp/evidence/M8/logs/m8a-browser-domains.log`, `m8a-browser-all.log` | `2 passed`, full suite `15 passed` |
| `make check` | PASS | `.check-logs/` (latest run) | all steps `ok` |
| VM (`v0.8.0-rc.1`): upgrade, certificate cases, Check again, redirects, rejected route, doctor, demo state, denied logins | see § M8a on dermaga-vm | `tmp/evidence/M8/logs/vm-*.log` | |

### m8a-negative-controls.log

```text
detected (test fails as it must): TestSyncApp_DNSGate_DEC38
detected (test fails as it must): TestSyncApp_FailedOrderLeavesRoute_DEC38
detected (test fails as it must): TestSyncApp_FailedOrderLeavesRoute_DEC38
detected (test fails as it must): TestApplyRoute_TraefikRejects_RestoresAndKeepsDB_APP10
detected (test fails as it must): TestApplyRoute_TraefikRejects_RestoresAndKeepsDB_APP10
detected (test fails as it must): TestApplyRoute_RefusedWhileSwitching
detected (test fails as it must): TestSyncApp_RewritesOutdatedRoute
detected (test fails as it must): TestDomainsAPI_Validation_APP2
detected (test fails as it must): TestDomainsAPI_APP2_TLS2_TLS3
detected (test fails as it must): TestExpiringSoon_TLS4
detected (test fails as it must): TestStoreMigration0005To0006_DEC38
detected (test fails as it must): TestSyncDomains_FailureLoggedOnce
detected (test fails as it must): TestApplyRoute_UsesRouteTimeout_APP10
detected (test fails as it must): TestExpiringSoon_TLS4
detected (test fails as it must): TestServerStatusCertificateWarningsArray_TLS4
undetected mutations: 0
```

The first run found one gap: `TestExpiringSoon_TLS4` only checked the exact 1/3 point, so a wrong 1/3
threshold passed; the test now checks 1/4 left (no warning) and the mutation is detected.

## M8a on dermaga-vm (`v0.8.0-rc.1`)

Release binary from GitHub (`sha256sum -c` OK, `dermaga version v0.8.0-rc.1 (commit 29a935e)`,
`vm-release-download.log`), installed per SETUP §6.3. Baseline before any change in `vm-baseline.log`
(v0.7.0-rc.5, Pebble with `PEBBLE_VA_ALWAYS_VALID=1`, certificates for `hooks` and `testapp` until 25 Feb 2027).
Scripts: `test/vm/setup_pebble.sh`, `test/vm/test_dns.sh`, `test/vm/seed.sh` (committed) and
`tmp/evidence/M8/vm-*.sh` (run scripts). The panel API was called through `tmp/evidence/M8/vmapi.sh` (login on the
VM, password never printed).

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| New Pebble setup (real validation, `pebble-dns`, `dermaga-test-dns`, drop-in), existing domains registered, testapp HTTPS 200, second run changes nothing | PASS | `vm-pebble-setup.log` | second run: every container "up to date", "drop-in unchanged" |
| Upgrade 0.7.0-rc.5 → 0.8.0-rc.1 under `oha` 50 req/s for 120 s | PASS | `vm-upgrade.log` | see below |
| Certificate cases: good → active, wrong → waiting with the record, fail → failed with the real reason, out of the route, next try | PASS (after the account reset) | `vm-cert-cases.log`, `vm-check-again.log` | first attempt failed for all three: see Finding 2 |
| "Check again" brings failed domains back into the route | PASS | `vm-check-again.log` | good and www active ~20 s later; fail back in the route, fails again, out again |
| No verify router left after the watcher's applies | PASS | `vm-verify-router-check.log` | 3 reads 5 s apart: `app-testapp-host-0 app-testapp-host-1 app-testapp-redirect-0` |
| HTTP → HTTPS and www → primary | PASS | `vm-redirects.log` | see below |
| A route change Traefik does not load: route file byte-identical, domains unchanged, testapp keeps serving, change succeeds after the restore | PASS | `vm-route-rejected.log` | |
| ... and the panel shows Traefik's error | **FAIL** | `vm-route-rejected.log` | `curl: (52) Empty reply from server` after ~30 s: Finding 1, fixed for rc.2 |
| doctor: test resolver warning; a real 5-minute certificate warned by doctor, the dashboard API and the domain status; ok again after the restore | PASS | `vm-doctor.log` | see below |
| Demo state (`seed.sh`) and M7/M8 invariants | PASS | `vm-seed.log`, `m8-invariants-control.log` | routes = good, testapp, www; not routed = fail, wrong; control 7/7 |
| Real panel, Domains tab | PASS | `vm-domains-shot.log` | screenshots below |
| Denied logins last, VM-side unban, new `ssh dermaga` ≥ 30 s later | PASS | `vm-m3-access.log`, `vm-final-ssh.log` | bans 4 → 5; new login 12:57:19; `ssh dermaga` 12:57:27 (89 s after the last denied attempt) |

### vm-upgrade.log

```text
=== upgrade 12:33:00
.local/bin/dermaga.new: OK
restarted 12:33:01
=== after
dermaga version v0.8.0-rc.1 (commit 29a935e)
schema version: 6
Traefik restarted: no
--- route of testapp: routers before -> after
app-testapp
app-testapp-host-0
Warning: DNS checks use the test resolver 127.0.0.1:8053 (DERMAGA_DNS_RESOLVER)
traefik error lines: 0
{"domain":"testapp.dermaga.test","role":"primary","dns_verified":true,"cert":"active","expires":"2027-02-25T00:55:59Z"}
status codes: {"200":6001}
errors: {}
RESULT upgrade: oha non-2xx=0 connection-errors=0
```

### vm-check-again.log (certificate cases after the account reset)

```text
12:42:31 testapp=active fail=requesting good=requesting www=requesting
12:42:42 testapp=active fail=requesting good=requesting www=active
12:42:52 testapp=active fail=requesting good=active www=active
12:43:02 testapp=active fail=failed good=active www=active
{"domain":"fail.dermaga.test","cert":"failed","reason":"The certificate authority could not reach this server on port 80 in time.","fix":"Check that the A record points to this server and that no firewall or proxy blocks port 80, then press Check again.","next_retry":"2026-11-27T06:43:01Z","detail":"unable to generate a certificate for the domains [fail.dermaga.test]: resolver: one or more domains had a problem: [fail.dermaga.test: invalid authorization: ac"}
{"domain":"wrong.dermaga.test","cert":"waiting_dns"}
--- routers (fail.dermaga.test out again, wrong.dermaga.test never in)
app-testapp-host-0: Host(`good.dermaga.test`)
app-testapp-host-1: Host(`testapp.dermaga.test`)
app-testapp-redirect-0: Host(`www.testapp.dermaga.test`)
app-testapp-verify: Host(`testapp.dermaga.test`) && Header(`X-Dermaga-Verify`, `69980be9070bfb04379d7abe386da6b7`)
--- HTTPS
good.dermaga.test https 200
testapp.dermaga.test https 200
```

The `app-testapp-verify` router is the watcher's apply caught between its two writes (`vm-verify-router-check.log`:
gone in three later reads). `vm-cert-cases.log` shows `wrong.dermaga.test` with `"record":"A wrong.dermaga.test -> 192.168.122.217"` and
never in the route file; its negative control (`wrong https 000`, no TLS for a domain without a router).

### vm-redirects.log

```text
--- http://testapp.dermaga.test/a?b=1 (expect a permanent redirect to https)
301 -> https://testapp.dermaga.test/a?b=1
--- https://www.testapp.dermaga.test/a?b=1 (expect 301 to the primary, path and query kept)
301 -> https://testapp.dermaga.test/a?b=1
--- http://www.testapp.dermaga.test/ followed to the end (http -> https -> primary)
final 200 https://testapp.dermaga.test/ after 2 redirects
--- HEAD on the www alias (Traefik answers 308 for non-GET, spike)
HTTP/2 308
--- negative control: the primary over https is served, no redirect
200 ->
```

### vm-route-rejected.log

Traefik's file provider was frozen by making dermaga's own `00-global.yml` invalid for 34 s (its bytes saved
first and written back exactly, `00-global.yml restored exactly: yes`); no foreign file was placed in the live
directory. Traefik logged `collecting file configs: /etc/traefik/dynamic/00-global.yml: yaml: line 1: did not
find expected ',' or ']'` and kept serving the last good configuration.

```text
=== PUT with edit.dermaga.test added
curl: (52) Empty reply from server
HTTP 000
testapp https 200
route file unchanged: yes
domains after: ["testapp.dermaga.test","fail.dermaga.test","good.dermaga.test","wrong.dermaga.test","www.testapp.dermaga.test"]
=== positive control: the same PUT now
HTTP 200
```

### vm-doctor.log

```text
[WARN] dns resolver   DNS checks use the test resolver 127.0.0.1:8053
12:52:22 {"status":"active","expires_at":"2026-11-27T05:53:06Z","expiring_soon":true}
[WARN] certificates   The certificate for expiring.dermaga.test expires in 0 days (27 Nov 2026) and has not been renewed.
--- dashboard API: certificate_warnings
["The certificate for expiring.dermaga.test expires in 0 days (27 Nov 2026) and has not been renewed."]
--- doctor after the restore (certificates ok; resolver warning stays while the drop-in is set)
[OK  ] certificates   no certificate close to expiry (7 domains)
null
```

("0 days" and `null` are Findings 3 and 4.)

### Findings

1. **The panel got no answer when Traefik did not load a route change** (APP-10 "shows the error"). The engine
   waited the 30 s switch timeout for the proof; the panel's HTTP write timeout is 15 s (`SEC-15`), so the reply
   was cut. Route and rows were kept correctly. Fix (local, for rc.2): `RouteTimeout` (default 10 s) for route
   changes and the watcher, the switch keeps 30 s; `TestApplyRoute_UsesRouteTimeout_APP10`,
   `TestRouteProofFitsWriteTimeout_APP10`, mutation detected. The verify-timeout wording is now neutral ("Traefik
   did not answer through the verify router within …") for both uses.
2. **A new Pebble forgets Traefik's ACME account**: every order failed with `accountDoesNotExist` after the new
   Pebble started, and Traefik did not register again. Test-environment cause (Let's Encrypt keeps accounts):
   `setup_pebble.sh` now drops the `le` account from `acme.json` for each new Pebble container and restarts
   Traefik. The reason was the generic "refused"; it now has plain words (rc.2).
3. "expires in 0 days" for a certificate with less than a day left → "expires in less than a day" / "expired on"
   with the time (rc.2).
4. `certificate_warnings` was `null` when empty → always a list (rc.2).
5. **A Traefik restart is not free of errors**: the account-reset restart under `oha` (40 s) gave
   `{"200":1950}` and `{"invalid peer certificate: UnknownIssuer":5,"tls handshake eof":46}`
   (`vm-check-again.log`). SETUP §6.3 claimed requests wait in the backlog; corrected. M8a's upgrade does not
   restart Traefik; releases that change Traefik's static config or image do (open item for M10).

### Screens (real panel on dermaga-vm)

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M8/screenshots/m8a-vm-domains-1280-light.png` | testapp → Domains (real VM) | 1280 | light | testapp active until 25 Feb 2027; fail.dermaga.test failed "could not reach this server on port 80 in time", next try 13:43; good active; wrong waiting with `A wrong.dermaga.test → 192.168.122.217`; www redirect active |
| `tmp/evidence/M8/screenshots/m8a-vm-domains-375-dark.png` | testapp → Domains (real VM) | 375 | dark | same rows stacked, readable after the colour transitions settled (a first capture taken mid-transition showed faded buttons) |

## M8a on dermaga-vm (`v0.8.0-rc.2`)

The VM was found shut off (the workstation had rebooted) and was started with `virsh start` (no revert, no
reboot). The test containers had exited with it; `setup_pebble.sh up` recreated them, reset Traefik's ACME account
and restarted Traefik (`rc2-env-after-boot.log`). Release binary from GitHub (`sha256sum -c` OK). Run scripts:
`tmp/evidence/M8/vm-upgrade-rc2.sh`, `vm-route-rejected-rc2.sh` (with `vm-route-rejected-ui.mjs`, the real panel
through the SSH tunnel), `vm-hourly-retry.sh`, `vm-teardown-rebuild.sh`.

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| Upgrade 0.8.0-rc.1 → 0.8.0-rc.2 under `oha` 50 req/s for 120 s | PASS | `vm-upgrade-rc2.log` | `{"200":6001}`, errors `{}`, `Traefik restarted: no`, routers unchanged, 0 Traefik error lines |
| A route change Traefik does not load: the API answers in time with Traefik's error | PASS | `vm-route-rejected-rc2.log` | `HTTP 502` after 10.6 s (incl. ssh and login) |
| ... and the panel shows it (Add domain dialog) | PASS | `vm-route-rejected-rc2.log` | dialog answered after 10.5 s with Traefik's error; route file byte-identical, domains unchanged, testapp 200; same change succeeds after the restore; demo set put back |
| Automatic hourly retry of `fail.dermaga.test` | PASS | `vm-hourly-retry.log`, `vm-hourly-retry-details.log` | back in the route at 02:19:57Z, real challenge timeout at 02:20:15Z, out again at 02:20:57Z; next retry 02:19:24Z → 03:20:57Z |
| `setup_pebble.sh down`, second `down`, rebuild with `seed.sh`, second `seed.sh` | PASS (after a fix) | `vm-teardown-rebuild.log` | see below; Finding 7 |
| Demo state | PASS | `rc2-demo-state.log` | testapp, good, www active; wrong waiting for DNS; fail failed, next retry 03:20 UTC |
| Denied logins last, VM-side unban, new `ssh dermaga` ≥ 30 s later | PASS | `vm-m3-access-rc2.log`, `vm-final-ssh-rc2.log` | bans 5 → 6; new login 09:24:25; `ssh dermaga` 09:24:31 (71 s after the last denied attempt) |

### vm-route-rejected-rc2.log

Traefik's file provider was frozen the same way as in the rc.1 run (dermaga's own `00-global.yml` made invalid for
31 s, `00-global.yml restored exactly: yes`).

```text
=== API: PUT with edit.dermaga.test added
{"error":"Traefik did not load the new route, so the previous route and settings stay in place: Error occurred during watcher callback: collecting file configs: /etc/traefik/dynamic/00-global.yml: yaml: line 1: did not find expected ',' or ']'"}
HTTP 502
API answered after 10.6 s (includes two ssh round trips and the login)
=== panel: Add domain edit.dermaga.test
panel answered after 10.5 s; dialog open: true
dialog error: Traefik did not load the new route, so the previous route and settings stay in place: Error occurred during watcher callback: collecting file configs: /etc/traefik/dynamic/00-global.yml: yaml: line 1: did not find expected ',' or ']'
testapp https 200
route file unchanged: yes
=== positive control: the same PUT now
HTTP 200
```

The rc.1 run of the same check (`vm-route-rejected.log`, `curl: (52) Empty reply from server`) is the negative
control.

### vm-hourly-retry.log

Polled the DB read-only every 20 s (no panel logins): `cert_requested_at cert_failed_at | fail.dermaga.test in the
route file`.

```text
=== before (panel)
{"status":"failed","next_retry":"2026-12-01T02:19:24Z","reason":"The certificate authority could not reach this server on port 80 in time."}
09:19:55 2026-12-01T01:18:24Z 2026-12-01T01:19:24Z 0
09:20:16 2026-12-01T02:19:57Z None 1
09:20:56 2026-12-01T02:19:57Z None 1
09:21:16 2026-12-01T02:19:57Z 2026-12-01T02:20:57Z 0
=== after (panel)
{"status":"failed","next_retry":"2026-12-01T03:20:57Z","reason":"The certificate authority could not reach this server on port 80 in time."}
next retry: 2026-12-01T02:19:24Z -> 2026-12-01T03:20:57Z; seen back in the route: yes
RESULT hourly retry: PASS
```

`vm-hourly-retry-details.log` (the run script's own Activity and journal queries had a jq path and a time-zone
error; they were run again afterwards):

```text
2026-12-01T02:20:57Z domain_cert_failed: Certificate for fail.dermaga.test failed; it leaves the route until 03:20 UTC or Check again
"detail":"... urn:ietf:params:acme:error:connection :: Get \"http://fail.dermaga.test:80/.well-known/acme-challenge/...\": context deadline exceeded (Client.Timeout exceeded while awaiting headers)]"
```

The script fails when the domain is never seen back in the route or the next retry does not move at least an hour
forward; that failing path was not exercised on the VM (the minutes before 02:19:24Z, all `0`, show the state it
would have timed out on).

### vm-teardown-rebuild.log

```text
--- after down
containers:
drop-in:
state dir: absent
dermaga env:
traefik.yml caServer: "caServer": "https://pebble:14000/dir"
testapp.dermaga.test https 200
good.dermaga.test https 200
[OK  ] dns resolver   DNS checks use the system resolver
=== seed.sh again (idempotent: nothing restarted)
pebble-dns: up to date
dermaga-test-dns: up to date
pebble: up to date
traefik.yml already points at Pebble; account current
drop-in unchanged
PASS: M7 invariants hold
RESULT teardown and rebuild: PASS
```

The rebuild restarted Traefik once (new Pebble → account reset), test environment only. `traefik.yml` stays
pointed at Pebble after `down`, as SETUP §7.5 says.

### Findings (rc.2 run)

6. **Wrong reason when the server cannot reach the certificate authority.** Right after the boot, before Pebble
   ran, the watcher's retry failed with `cannot get ACME client get directory at 'https://pebble:14000/dir': …
   i/o timeout`; the panel said "The certificate authority could not reach this server on port 80 in time" (the
   `timeout` match). In production this is a server without outgoing connection or DNS to Let's Encrypt. Fixed
   locally: "This server could not reach the certificate authority." with a fix about outgoing connection and DNS
   (`TestACMEErrors_TLS3`, red before the change).
7. **`setup_pebble.sh down` left `~/.config/dermaga-test` behind**: the script replayed the DNS records after
   `down` too, and `test_dns.sh` recreates its folder. The first teardown run printed `state dir: present` after
   `down` (that run's log was replaced by the rerun; the assertion now in `vm-teardown-rebuild.sh` fails on it).
   Fixed: replay only after `up`; rerun PASS.
8. The owner's rule from this review: every release whose upgrade restarts Traefik says so in `CHANGELOG.md` and
   in the upgrade notes (SETUP §6.3, now with a table), with the impact measured in its VM upgrade run. rc.1 and
   rc.2 restart nothing.

### Screens (rc.2)

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M8/screenshots/m8a-rc2-vm-route-rejected-1280-light.png` | testapp → Domains → Add a domain (real VM) | 1280 | light | dialog with `edit.dermaga.test`, field outlined red, Traefik's error below it ("Traefik did not load the new route, so the previous route and settings stay in place: … 00-global.yml: yaml: line 1 …"), Alias selected, Save enabled again |

## Acceptance criteria (M8b, local)

Working tree on top of `cc4700a` (uncommitted M8b), before the `v0.8.0-rc.3` tag. The VM part follows after the tag.

| Criterion (req ID) | Status | Log file | Excerpt |
| --- | --- | --- | --- |
| Spike: which no-op stands in for a default that is off, and does a verify router in `00-global.yml` prove the file (throwaway Traefik v3.7.19 on the workstation, zero residue) | PASS | `tmp/evidence/M8/logs/spike-m8b-noop.log` | see below |
| Migration 0007 from a 0006 database: an existing app gets the defaults (server headers, compression on, server rate limit); routing round-trips; hashes never in the app's JSON | PASS | `tmp/evidence/M8/logs/m8b-go-tests.log` | `TestStoreMigration0006To0007_DEC43`, `TestSetAppRouting_APP4` |
| REL-8, APP-3: the default headers in `00-global.yml` equal `vps-setup.sh`'s (commit `8fe4cb1`), rate limit 100/s burst 200, compression | PASS | same | `TestDefaultHeadersMatchVPSSetup` |
| DEC-42, DEC-43: app routes reference `default-*@file`; own headers, all off, full chain in the order headers → allowlist → rate limit → basic auth → buffering → compress → strip prefix; custom defaults with the global verify router; golden files | PASS | same | `TestTraefikGolden` (new `full-chain`, `headers-off`, `global-custom-verify`; 12 updated) |
| SEC-16: header names and values that could break out of the file or the response are refused | PASS | same | `TestTraefikInjectionRejection` |
| APP-10, APP-11: a defaults change is proven through the global verify router before it is saved; Traefik refusing it restores the previous file and keeps the setting; an outdated `00-global.yml` is replaced, a current one is not touched, a foreign one is left alone; the watcher syncs it before app routes | PASS | same | `TestApplyDefaults_ProvenThenSaved_APP11`, `TestApplyDefaults_TraefikRejects_RestoresAndKeepsSetting_APP10`, `TestSyncGlobal_UpgradesOldFile_LeavesForeign`, `TestSyncDomains_SyncsGlobalFirst` |
| APP-4, APP-10: a routing change goes into the proven route and is saved only by commit | PASS | same | `TestApplyRoute_WithRouting_APP4` |
| APP-3, APP-4: API (authentication on 5 routes, defaults of an existing app, own headers, middleware with a hashed user at cost 5, existing user keeps the hash, no hash or password in responses or Activity) | PASS | same | `TestRoutingAPI_APP3_APP4` |
| APP-3, APP-4: refused input (header name, newline value, reserved header, duplicate, rate mode and values, password under 12, new user without password, username, allowlist, body over 32 MB) changes nothing | PASS | same | `TestRoutingAPI_Validation_APP3_APP4` |
| APP-10: a middleware change Traefik does not load answers 502 with the reason and keeps the routing | PASS | same | `TestRoutingAPI_TraefikRejects_APP10` |
| APP-11: defaults saved after proof, apps using them keep their route file, counts, validation, rejected file keeps the old defaults; new apps take the default limits | PASS | same | `TestDefaultsAPI_APP11`, `TestCreateAppUsesDefaultLimits_APP11` |
| Negative controls: 20 code mutations, each must make its test fail | PASS | `tmp/evidence/M8/logs/m8b-negative-controls.log` | `undetected mutations: 0` (a first run found the bcrypt-cost test tautological; it now checks 5 directly) |
| Browser: Headers & Middleware tab (defaults and preview, custom list prefilled, remove/add, turn all off, compression, custom rate, add user with Generate, field error at the field, Traefik refusal, success), Settings → Defaults (usage counts, field error, refusal, save); axe WCAG AA at 1280 and 375 in both themes; full suite | PASS | `tmp/evidence/M8/logs/m8b-browser.log` | `17 passed` |
| `make check` | PASS | `tmp/evidence/M8/logs/m8b-make-check.log` | `=== make check passed successfully ===` |
| VM (`v0.8.0-rc.3`): upgrade with the Traefik-restart statement, REL-8 comparison, `curl -sI` change, compression, rate limit, basic auth, allowlist, body limit, defaults only on apps without overrides, refusals restored, the two rc.2-run fixes, demo state | see § M8b on dermaga-vm | `tmp/evidence/M8/logs/vm-*rc3*.log` and others | |

### spike-m8b-noop.log

```text
=== empty headers (expected invalid)
HTTP/1.1 404 Not Found
{"level":"error","providerName":"file","error":"collecting file configs: /dyn/00-global.yml: headers cannot be a standalone element (type *dynamic.Headers)", ...
=== empty chain
HTTP/1.1 418 I'm a teapot
X-Dermaga-Verify: tok123
X-Frame-Options: SAMEORIGIN
wrong token: 404
=== negative control: missing middleware
HTTP/1.1 404 Not Found
{"level":"error","entryPointName":"verify","routerName":"dermaga-global-verify@file","error":"middleware \"missing@file\" does not exist", ...
residue: 0
```

An empty `headers` middleware stops the whole file, so a default that is off is rendered as an empty chain
(DEC-45). A router that references a missing middleware is disabled, so a broken global file can never answer
the proof.

### Screens (M8b, API mocked)

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M8/screenshots/m8b-routing-1280-light.png` | App → Headers & Middleware | 1280 | light | Security headers on server defaults with the open preview (7 headers, Server and X-Powered-By "removed from responses"); Middleware: compression on, server default 100/s burst 200, user alice with "unchanged", Generate and Remove, allowlist, max body with the 32 MB reason |
| `tmp/evidence/M8/screenshots/m8b-routing-375-dark.png` | App → Headers & Middleware | 375 | dark | same sections stacked, preview values wrap, rate inputs wrap to two lines, all readable |
| `tmp/evidence/M8/screenshots/m8b-middleware-refused-1280-light.png` | App → Headers & Middleware | 1280 | light | headers "Custom for this app" turned off (preview "None besides what the app sends.", "Saved and live."); middleware with compression off, custom 10/s burst 20, bob with a generated password and "Copy this password now", allowlist, 8 MB, and Traefik's refusal in red under the form |
| `tmp/evidence/M8/screenshots/m8b-defaults-1280-light.png` | Settings → Defaults | 1280 | light | new-app limits 512m / 1.0 / 128, header editor with the 7 defaults and "Used by 1 of 2 apps", rate limit 100/s burst 200 with Off, Save defaults |
| `tmp/evidence/M8/screenshots/m8b-defaults-375-dark.png` | Settings → Defaults | 375 | dark | same, header rows stacked (name, value, Remove), readable |

In the full-page captures at 1280 the sidebar sits lower than on screen: Playwright stitches the page while the
sticky sidebar moves with the scroll.

## M8b on dermaga-vm (`v0.8.0-rc.3`)

Release binary from GitHub (`sha256sum -c` OK), installed per SETUP §6.3. Run scripts in `tmp/evidence/M8/`:
`vm-upgrade-rc3.sh`, `vm-rel8.sh`, `vm-headers-defaults.sh`, `vm-full-chain.sh`, `vm-routing-refused.sh`,
`vm-ca-unreachable.sh`, `vm-teardown-rebuild-rc3.sh`, `vm-routing-shot.mjs`. The basic-auth password was
generated into the gitignored `tmp/evidence/M8/vm-basic-auth-pass.txt` and never printed (0 occurrences in the logs).

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| Upgrade 0.8.0-rc.2 → 0.8.0-rc.3 under `oha` 50 req/s for 120 s; Traefik restart? | PASS | `vm-upgrade-rc3.log` | `{"200":6001}`, errors `{}`, **`Traefik restarted: no`**, schema 7, `00-global.yml` and testapp's route rewritten with proof, no sync failure in Activity |
| REL-8: headers equal a temporary Traefik configured like `vps-setup.sh` 8fe4cb1 (`secure@file` on `websecure` + per-app Permissions-Policy, same image, same container) | PASS | `vm-rel8.log` | identical with `Accept-Encoding: identity` and `gzip`; comparator negative control reports a dropped header; zero residue |
| ... first two attempts | FAIL (my reproduction) | `vm-rel8-first-run-without-http3.log`, `vm-rel8-second-run-port-18443.log` | only `alt-svc` differed: the throwaway lacked `vps-setup.sh`'s `http3: {}`, then advertised its own port 18443 instead of 443 |
| APP-3, REL-8: a header change shows in `curl -sI` within seconds | PASS | `vm-headers-defaults.log` | PUT answered after 2.35 s (proof included), `curl -sI` showed it 0.04 s later |
| APP-11: defaults change only on apps without overrides | PASS | same | skipped testapp while it had its own list; reached it after it went back to the defaults, 1.38 s after the PUT, without a new route file; route file as before the run at the end |
| APP-4 full chain on real Traefik (allowlist + rate limit + basic auth + body limit + compression together) | PASS | `vm-full-chain.log` | see below |
| APP-10: headers, middleware and defaults changes Traefik refuses | PASS | `vm-routing-refused.log` | each 502 after 10.5–10.6 s with Traefik's error; `app-testapp.yml` and `00-global.yml` byte-identical, settings unchanged; positive control 200 |
| rc.2-run fix: CA-unreachable reason, Traefik without an ACME client (the case found after the boot) | PASS | `vm-ca-unreachable-fresh-client.log` | "This server could not reach the certificate authority." with the outgoing-connection fix; Pebble back after reconnecting |
| ... Traefik that already has its ACME client | **FAIL** | `vm-ca-unreachable-cached-client.log` | still "could not reach this server on port 80": Finding 9, fixed for rc.4 |
| rc.2-run fix: `setup_pebble.sh down` leaves no `~/.config/dermaga-test`; second `down`; rebuild with `seed.sh`; second `seed.sh` | PASS | `vm-teardown-rebuild-rc3.log` (kept, owner request) | `state dir: absent` after `down`; second seed: everything "up to date", invariants PASS |
| Demo state: testapp with a domain, a www redirect, its own headers (`X-Demo-Header`) and basic auth | PASS | `vm-demo-routing.log`, `vm-teardown-rebuild-rc3.log` | `x-demo-header: dermaga demo`, `without credentials: 401` |
| Gzip on a real response | see § rc.4 run (PASS) | | in rc.3: testapp's responses were 10 bytes, below Traefik's 1 KB threshold (the chain carries `default-compress@file` and responses carry `Vary: Accept-Encoding`); needs a larger file in the test app (owner push) |
| Denied logins last, VM-side unban, new `ssh dermaga` ≥ 30 s later | PASS | `vm-m3-access-rc3.log`, `vm-final-ssh-rc3.log` | bans 6 → 7; new login 18:12:28; `ssh dermaga` 18:12:34 (72 s after the last denied attempt) |

### vm-full-chain.log

```text
--- route chain
default-headers@file -> app-testapp-allowlist -> app-testapp-ratelimit -> app-testapp-auth -> app-testapp-buffering -> default-compress@file
auth users: ['demo:<bcrypt cost 05>']
=== from the workstation (on the allowlist)
ok   no credentials: 401
ok   wrong password: 401
ok   right password: 200
ok   2 MB body: 413
ok   100 KB body passes the chain to the app: 501 (busybox httpd's own answer to a POST)
--- 30 requests at once with credentials (rate 5/s, burst 10)
           6 200
          24 429
=== from the VM itself (127.0.0.1, not on the allowlist)
ok   VM loopback: 403
=== allowlist changed to 203.0.113.0/24 (excludes the workstation)
ok   right password, not on the allowlist: 403
ok   no credentials, not on the allowlist (allowlist runs before basic auth): 403
RESULT full chain: PASS
```

The one Traefik error line in that window is the 413 itself (`middlewareType":"Buffer" ... request body over
limit`), which led to Finding 10.

### vm-ca-unreachable-cached-client.log

```text
=== block: podman network disconnect web pebble 17:59:55
18:01:21 {"status":"failed","reason":"The certificate authority could not reach this server on port 80 in time.", ...
  "detail":"unable to generate a certificate for the domains [fail.dermaga.test]: unable to communicate with the API server: error: Post \"https://pebble:14000/order-plz\": net/http: timeout awaiting response headers"}
FAIL reason: The certificate authority could not reach this server on port 80 in time.
```

### Findings (rc.3 run and review), fixed locally for rc.4

9. **The CA-unreachable fix of rc.3 was incomplete.** It matched only "cannot get ACME client" (Traefik without
   a client yet). Once Traefik has its client, the order fails with "unable to communicate with the API server",
   lego's wording for any HTTP failure towards the CA (the no-client message contains it too). `PlainReason`
   now matches that; the VM's exact text is in `TestACMEErrors_TLS3` (`rc4-ca-reason-red.log` red,
   `rc4-ca-reason-green.log` green).
10. **A per-request error could become the reason for a refused change.** The body limit logs each 413 at level
    error; `LastConfigError` took the newest error that was not an ACME one, so a 413 during a 10 s proof would
    be shown as Traefik's reason. Lines with `middlewareType` (per-request) are skipped now
    (`TestLastConfigError_APP10`, red before the change).
11. **Upgrade gap in the reconciler (owner request).** Routes the reconciler writes at start (crash recovery
    mid-switch, missing route files) used `default-*@file` names that the `00-global.yml` of the previous version
    may lack (`default-headers` is new in rc.3). `reconciler.inlineMissingDefaults` reads the current file and puts
    the built-in value into the route for any missing name (headers and rate limit inline, compression off until
    the watcher's proven rewrite). `TestReconcile_RouteNeverReferencesUndefinedDefault` uses rc.2's real global
    file: red without the fix, green with it (`rc4-upgrade-gap-red.log`, `rc4-upgrade-gap-control.log`); with a
    current file the route keeps the references. The demo-state invariants check the same on the VM, with a new
    negative control (`m8-invariants-control.log`, 8/8).
12. Negative controls for 9–11: `rc4-negative-controls.log`, 5 mutations, all detected.

### Screens (real panel on dermaga-vm, v0.8.0-rc.3)

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M8/screenshots/m8b-vm-routing-1280-light.png` | testapp → Headers & Middleware | 1280 | light | "Custom for this app" with the 7 defaults plus `X-Demo-Header: dermaga demo`, open preview; middleware: compression on, server default 100/s burst 200, user demo "unchanged", empty allowlist, no body limit |
| `tmp/evidence/M8/screenshots/m8b-vm-routing-375-dark.png` | testapp → Headers & Middleware | 375 | dark | same, rows stacked, preview wraps, readable |
| `tmp/evidence/M8/screenshots/m8b-vm-defaults-1280-light.png` | Settings → Defaults | 1280 | light | 512m / 1.0 / 128, the 7 default headers "Used by 0 of 1 app", rate limit 100/s burst 200 "Used by 1 of 1 app" |

## M8b on dermaga-vm (`v0.8.0-rc.4`)

Release binary from GitHub (`sha256sum -c` OK). testapp runs with the demo state's basic auth, so `oha` and
`curl` send user `demo` (password from the gitignored file, 0 occurrences in the logs). Run scripts in
`tmp/evidence/M8/`: `vm-upgrade-rc4.sh`, `vm-ca-unreachable.sh` (MODE=cached, now with a warm-up order),
`vm-gzip.sh`.

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| Upgrade 0.8.0-rc.3 → 0.8.0-rc.4 under `oha` 50 req/s for 120 s; Traefik restart? | PASS | `vm-upgrade-rc4.log` | `{"200":6001}`, errors `{}`, **`Traefik restarted: no`**, `app-testapp.yml` and `00-global.yml` byte-identical, 0 Traefik error lines; p50 3.9 ms (1.8 ms in rc.3's run without basic auth: the bcrypt check per request) |
| CA-unreachable reason with Traefik's ACME client already stored (Finding 9) | PASS | `vm-ca-unreachable-cached-client-rc4.log` | see below |
| Real gzip on `/big.txt` (4 KB, `r3p-dev/dermaga-test-app` `fba0883`) after redeploying testapp | PASS | `vm-gzip.log` | see below |
| Demo state and invariants (r2 live, r1 kept for rollback, routes = good, testapp, www) | PASS | `vm-seed-rc4.log` | everything "up to date", `PASS: M7 invariants hold` |
| Denied logins last, VM-side unban, new `ssh dermaga` ≥ 30 s later | PASS | `vm-m3-access-rc4.log`, `vm-final-ssh-rc4.log` | bans 7 → 9 (`sshd` and, after the day's runs, `recidive`; both unbanned by the timers); `ssh dermaga` 18:37:43, 122 s after the last denied attempt |

### vm-ca-unreachable-cached-client-rc4.log

```text
=== warm: one real order with Pebble reachable, so Traefik holds its ACME client 18:29:48
traefik running since (not restarted below): Tue 2026-12-01 11:10:18 UTC
=== block: podman network disconnect web pebble 18:30:32
HTTP 409
18:32:36 {"status":"failed","reason":"This server could not reach the certificate authority.","fix":"Check the server's outgoing internet connection and DNS (it must reach the certificate authority on port 443), then press Check again.", ... "detail":"unable to generate a certificate for the domains [fail.dermaga.test]: unable to communicate with the API server: e
traefik running since: Tue 2026-12-01 11:10:18 UTC
ok   Traefik used its stored ACME client (the order itself failed)
ok   reason names the server-to-CA problem
ok   no port-80 blame
ok   Pebble reachable again: the usual challenge timeout
```

The rc.3 run of the same case (`vm-ca-unreachable-cached-client.log`, port-80 wording) is the negative control.

### vm-gzip.log

```text
{"id":"dep_5e01ee16192e9407bb8f28fd","release_number":2,"commit_hash":"fba0883ecdf9f142f44b4efc3ef56fd8352efbda","commit_message":"test: serve a 4 KB file to show compression","status":"queued"}
release status: active 18:34:50
oha during the redeploy: {"200":895}, errors {}
=== /big.txt with Accept-Encoding: gzip
content-encoding: gzip
content-length: 52
bytes on the wire: 52; after gunzip: 4096; first line: dermaga
=== negative control: /big.txt without Accept-Encoding
content-length: 4096
ok   no Content-Encoding
ok   4096 plain bytes
=== / (10 bytes) with Accept-Encoding: gzip: below the 1 KB threshold
content-length: 10
ok   small response not compressed
RESULT gzip: PASS
```

### Finding 13 (rc.4 run; fixed in rc.5, see below)

The `HTTP 409` above: at 11:30:31Z the domain watcher marked `fail.dermaga.test` failed (`domain_cert_failed` in
Activity) and applied the route without it; "Check again" one second later found the app lock taken and answered
"A release of this app is starting or switching traffic. Save again when it is live." No release was running.
The domain state was saved by that "Check again" and the next watcher tick applied the route, so the outcome was
right, but the message is wrong, and a Save of domains, headers or middleware in that second gets the same
refusal. Proposed fix: record who holds the app lock; a panel change waits briefly (a route proof normally takes
under a second) when the holder is a route apply, and otherwise says plainly which kind of change is running.

## rc.5: finding 13 (app lock holder), local

Working tree on top of `425536c`, before the `v0.8.0-rc.5` tag. DEC-46.

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| Deliberate repro: Save (`ApplyRoute`) and Check again (`SyncApp(…, true)`) while the watcher's route proof is held for 300 ms, before the fix | FAIL (as it must) | `tmp/evidence/M8/logs/rc5-lock-red.log` | both: `another release of this app is starting or switching traffic`, the VM's wording |
| Same test after the fix | PASS | `tmp/evidence/M8/logs/rc5-lock-green.log` | both wait for the watcher (0.35 s, 0.37 s) and succeed |
| Refusals name the holder: watcher past the 2 s wait, a new release, a rollback, another route change; only the watcher is waited for | PASS | same | `TestBusyNamesTheRunningChange`, `TestApplyRoute_RefusedWhileSwitching` |
| Budget: 2 s wait + 10 s proof + 2 s margin below the 15 s write timeout | PASS | `tmp/evidence/M8/logs/rc5-make-check.log` | `TestRouteProofFitsWriteTimeout_APP10` |
| Negative controls: 6 mutations (no wait, wait for any holder, watcher locking as a panel change, holder not recorded, watcher using the panel path, a 4 s wait) | PASS | `tmp/evidence/M8/logs/rc5-negative-controls.log` | `undetected mutations: 0` |
| Race detector on the lock, route, sync, rollback and redeploy tests | PASS | `tmp/evidence/M8/logs/rc5-lock-race.log` | `ok dermaga/internal/deploy` |
| `make check` | PASS | `tmp/evidence/M8/logs/rc5-make-check.log` | `=== make check passed successfully ===` |
| VM (`v0.8.0-rc.5`): upgrade with the Traefik-restart statement, deliberate repro of Check again and Save during a watcher proof, denied logins last | see § rc.5 on dermaga-vm | | Finding 14 |

The first version of the repro test held the wrong proof: `SyncDomains` syncs `00-global.yml` first, so the held
proof was the global file's and the panel change went through; the test now syncs the global file before it
holds the watcher. The server only passes `AppBusyError`'s text through (`writeRouteError`, rollback); no API
test checks the wording itself.

## rc.5 on dermaga-vm (`v0.8.0-rc.5`)

Release binary from GitHub (`sha256sum -c` OK). Scripts: `tmp/evidence/M8/vm-upgrade-rc5.sh`,
`vm-lock-repro.sh` with `vm-lock-repro-remote.sh` (runs on the VM: one login first, then it makes testapp's route
outdated so the watcher rewrites it, and sends Check again or Save the moment the watcher's verify token is in the
route file; a poller logs every token change at 10 ms).

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| Upgrade 0.8.0-rc.4 → 0.8.0-rc.5 under `oha` 50 req/s for 120 s; Traefik restart? | PASS | `vm-upgrade-rc5.log` | `{"200":6001}`, errors `{}`, **`Traefik restarted: no`**, route and global files byte-identical |
| Check again during a watcher proof (expect 200 after a short wait) | **FAIL** | `vm-lock-repro.log` | caught: sent while the watcher's token was in the file; **409 after 2.03 s** with the watcher's wording; the watcher's proof took 2.11 s |
| Save during a watcher proof (expect 200 after a short wait) | **FAIL** | same | caught likewise; **409 after 2.01 s**; the watcher's proof took 2.10 s |
| Stalled watcher proof (Traefik frozen through `01-hook-domain.yml`): expect 409 after ~2 s naming the watcher | PASS | same | 409 after 2.03 s: "dermaga is updating this app's route by itself (DNS or certificate check). Try again in a few seconds." |
| After the stalled variant: `01-hook-domain.yml` restored, testapp 200, hook domain, invariants | PASS | same, `vm-invariants-after-repro.log` | restored exactly; testapp 200; hook endpoint 401 for an unsigned POST, as before the freeze (its router serves only signed `POST /hooks/github-app`, so 200 needs a signed delivery, which needs the webhook secret: not done); invariants PASS once the watcher's next proof had finished (the script's first check ran mid-proof and reported a verify router: fixed in the script) |
| Denied logins last, VM-side unban, new `ssh dermaga` ≥ 30 s later | PASS | `vm-m3-access-rc5.log`, `vm-final-ssh-rc5.log` | bans 9 → 10; `ssh dermaga` 19:11:13, 74 s after the last denied attempt |

### vm-lock-repro.log (Check again)

```text
12:05:19.986 route made outdated; waiting for the watcher (it runs every minute)
12:05:50.591 request sent (check); watcher token ee2ee619f226f3b176428b5c69fe2a21 in the file at that moment: yes
12:05:52.631 answer: HTTP 409 after 2.025964 s
error: dermaga is updating this app's route by itself (DNS or certificate check). Try again in a few seconds.
--- verify token changes in app-testapp.yml
12:05:50.591 verify token in route file: ee2ee619f226f3b176428b5c69fe2a21
12:05:52.702 verify token in route file: none
```

### Finding 14: the 2 s wait of rc.5 is shorter than a real proof

The repro caught the window both times, so the overlap is shown; the refusal now names the watcher (rc.5's fix of
the wording works), but the change is refused instead of waiting. A route proof on the VM takes 2–3 s: Traefik
applies file changes at most every 2 s (`--providers.providersthrottleduration (Default: "2")` in the pinned
image's `--help`) and the probe asks every second. DEC-46's "under a second" came from M0's reload measurement
and was wrong. Fixed for rc.6 (below).

## rc.6: a wait long enough for a real proof, local

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| `TestPanelChangeWaitsForWatcherProof` with a 2.5 s watcher proof, before the fix | FAIL (as it must) | `tmp/evidence/M8/logs/rc6-lock-wait-red.log` | Save and Check again refused after 2 s with the watcher's wording, as on the VM |
| Same with `PanelLockWait` 4 s and `DefaultRouteTimeout` 8 s | PASS | `tmp/evidence/M8/logs/rc6-lock-wait-green.log` | both wait (2.64 s, 2.56 s) and succeed; 300 ms cases still pass; budget 4 + 8 + 2 s < 15 s |
| Negative controls: wait back to 2 s, wait 6 s, route timeout back to 10 s, no wait | PASS | `tmp/evidence/M8/logs/rc6-negative-controls.log` | `undetected mutations: 0` |
| Race detector | PASS | `tmp/evidence/M8/logs/rc6-lock-race.log` | `ok dermaga/internal/deploy` |
| `make check` | PASS | `tmp/evidence/M8/logs/rc6-make-check.log` | |
| VM (`v0.8.0-rc.6`): upgrade, the same repro expecting 200, stalled variant, denied logins last | see § rc.6 on dermaga-vm (PASS) | | |

## rc.6 on dermaga-vm (`v0.8.0-rc.6`)

Release binary from GitHub (`sha256sum -c` OK, after the Release workflow finished). Same scripts as rc.5, with the
fixed invariant timing and the stalled refusal expected after ~4 s.

| Check | Status | Log file | Result |
| --- | --- | --- | --- |
| Upgrade 0.8.0-rc.5 → 0.8.0-rc.6 under `oha` 50 req/s for 120 s; Traefik restart? | PASS | `vm-upgrade-rc6.log` | `{"200":6001}`, errors `{}`, **`Traefik restarted: no`**, route and global files byte-identical |
| Check again during a watcher proof: 200 after a short wait | PASS | `vm-lock-repro-rc6.log` | sent while the watcher's token was in the file; **200 after 4.25 s** |
| Save during a watcher proof: 200 after a short wait | PASS | same | likewise; **200 after 4.23 s** |
| Stalled watcher proof: 409 after ~4 s naming the watcher | PASS | same | 409 after 4.03 s, watcher wording |
| After the stall: `01-hook-domain.yml` restored, testapp, hook endpoint, invariants | PASS | same | restored exactly; no stale router and no verify router left; testapp 200; hook endpoint 401 for an unsigned POST, as before the stall (owner: enough, signed delivery proven in M7); `PASS: M7 invariants hold` |
| Denied logins last, VM-side unban, new `ssh dermaga` ≥ 30 s later | PASS | `vm-m3-access-rc6.log`, `vm-final-ssh-rc6.log` | bans 10 → 11; `ssh dermaga` 19:32:45, 102 s after the last denied attempt |

### vm-lock-repro-rc6.log (Check again)

```text
12:27:38.947 request sent (check); watcher token f1ca683f8e04f9a5753ca7d92182b737 in the file at that moment: yes
12:27:43.225 answer: HTTP 200 after 4.251318 s
--- verify token changes in app-testapp.yml
12:27:38.944 verify token in route file: f1ca683f8e04f9a5753ca7d92182b737
12:27:41.078 verify token in route file: none
12:27:41.122 verify token in route file: 0044452060b56f54aa81292cd1c11453
12:27:43.223 verify token in route file: none
RESULT check: PASS (sent during the watcher proof, answered 200)
```

The watcher's proof ended 2.13 s after the request was sent; 44 ms later the panel's own verify token was in the
file (it got the lock after waiting) and its proof ended 2.1 s later, just before the answer. Same pattern for Save.

### Release

`v0.8.0` prepared: CHANGELOG `## [0.8.0] - 2026-12-01`; the upgrade from 0.7.0 does not restart Traefik (no change to
its static configuration, unit or image since `v0.7.0`; every step from 0.7.0-rc.5 to 0.8.0-rc.6 measured without a
restart and with 0 errors under `oha`).

## Run & view

Locally: `make check`; `cd ui && EVIDENCE_MILESTONE=M8 bunx playwright test e2e/domains.test.ts e2e/routing.test.ts`.

On `dermaga-vm`: `test/vm/seed.sh` (Pebble with real validation, test DNS, demo domains, invariants), then
`ssh -N -L 7070:127.0.0.1:7070 dermaga-vm` and http://localhost:7070 → Apps → testapp → **Domains**
(good active, wrong waiting for DNS, fail failed with the next try, www redirecting); change a case with
`test/vm/test_dns.sh dermaga-vm good wrong.dermaga.test` and press **Check again**; testapp → **Headers & Middleware**
(own headers with `X-Demo-Header`, basic-auth user `demo`, whose password is in the gitignored
`tmp/evidence/M8/vm-basic-auth-pass.txt`); Settings → **Defaults**; Settings → **Hook Domain**;
Dashboard. HTTPS from the workstation: copy `~/.local/share/dermaga/traefik/pebble-minica.pem` and use
`curl --cacert <it> --connect-to <domain>:443:192.168.122.217:443 https://<domain>/`. Teardown:
`test/vm/setup_pebble.sh dermaga-vm down` (SETUP §7.5).

## Screens

Captured by `ui/e2e/domains.test.ts` (API mocked), opened and checked one by one.

| Local file | Page | Width | Theme | Shows |
| --- | --- | --- | --- | --- |
| `tmp/evidence/M8/screenshots/m8a-domains-1280-light.png` | App → Domains | 1280 | light | 4 rows: primary active until 25 Feb 2027, www redirect requesting, alias waiting with the A record and Check again, redirect failed with reason, fix, next try 12:31 and details; path prefix form |
| `tmp/evidence/M8/screenshots/m8a-domains-1280-dark.png` | App → Domains | 1280 | dark | same rows, amber and red boxes readable on dark |
| `tmp/evidence/M8/screenshots/m8a-domains-375-light.png` | App → Domains | 375 | light | rows stacked, Actions under each domain, Check again buttons full row, prefix form stacked |
| `tmp/evidence/M8/screenshots/m8a-domains-375-dark.png` | App → Domains | 375 | dark | same, dark |
| `tmp/evidence/M8/screenshots/m8a-add-domain-1280-light.png` | Add a domain dialog | 1280 | light | api.example.com, DNS not pointing here with the record and "you can save it now", Alias selected, www.api.example.com redirect checked |
| `tmp/evidence/M8/screenshots/m8a-add-domain-1280-dark.png` | Add a domain dialog | 1280 | dark | same, dark |
| `tmp/evidence/M8/screenshots/m8a-add-domain-375-light.png` | Add a domain dialog | 375 | light | stacked input and Check DNS, the www checkbox label wraps as one text block (fixed after a first capture split it into three columns) |
| `tmp/evidence/M8/screenshots/m8a-add-domain-375-dark.png` | Add a domain dialog | 375 | dark | same, dark; the www checkbox label wraps as one text block |
| `tmp/evidence/M8/screenshots/m8a-domains-refused-1280-light.png` | App → Domains | 1280 | light | red alert "Traefik did not load the new route, so the previous route and settings stay in place: middleware "x@file" does not exist", new.example.com primary, api and www.api added waiting for DNS |
| `tmp/evidence/M8/screenshots/m8a-dashboard-cert-warning-1280-light.png` | Dashboard | 1280 | light | amber alert: certificate for shop.example.com expires in 6 days (3 Dec 2026) and has not been renewed, with what to check |
| `tmp/evidence/M8/screenshots/m8a-dashboard-cert-warning-1280-dark.png` | Dashboard | 1280 | dark | same, dark |
| `tmp/evidence/M8/screenshots/m8a-dashboard-cert-warning-375-light.png` | Dashboard | 375 | light | alert above the server cards, wrapped |
| `tmp/evidence/M8/screenshots/m8a-dashboard-cert-warning-375-dark.png` | Dashboard | 375 | dark | same, dark |
| `tmp/evidence/M8/screenshots/m8a-hook-domain-cert-1280-light.png` | Settings → Hook Domain | 1280 | light | DNS matches, "HTTPS certificate active until 25 Feb 2027." above Save |

## How it works

See ARCHITECTURE §5.7 (flow, DNS gate, failed orders, watcher, route edits with the sequence diagram).
In short: Domains tab → `PUT /api/apps/{id}/domains` → `server.buildDomainSet` (validation, DNS check for new
domains) → `deploy.Engine.ApplyRoute` (app lock, route + verify router to the live release, token through
`:8099`, final route, then `store.ReplaceDomains`). The watcher (`RunDomainWatcher`, every minute) moves domains
through the DNS gate, takes failed orders out of the route and back after an hour, and re-applies routes that
differ from what the domains say (also after an upgrade).

M8b (ARCHITECTURE §5.8): Headers & Middleware tab → `PUT /api/apps/{id}/headers` or `/middleware` →
`server.validateHeaderRows` / `server.buildMiddleware` (validation, bcrypt for new passwords) →
`deploy.Engine.ApplyRoute` with the new `store.AppRouting` (same proof) → `store.SetAppRouting`. Settings → Defaults
→ `PUT /api/settings/defaults` → `deploy.Engine.ApplyDefaults` (`00-global.yml` with a verify router on `:8099`,
token back from `noop@internal`, final file, then the `defaults` setting). App routes reference
`default-headers@file`, `default-rate-limit@file` and `default-compress@file`, so one global write reaches every app
that uses the defaults. The watcher runs `SyncGlobal` before the app routes.

```mermaid
sequenceDiagram
    participant UI as Settings → Defaults
    participant API as PUT /api/settings/defaults
    participant E as deploy.Engine.ApplyDefaults
    participant G as 00-global.yml
    participant T as Traefik :8099
    participant DB as settings.defaults
    UI->>API: headers, rate limit, new-app limits
    API->>API: validate
    API->>E: defaults, commit = SetSetting
    E->>G: defaults + global-verify router (token, noop@internal)
    E->>T: GET Host global.dermaga.internal with X-Dermaga-Verify, until the token comes back
    alt token seen
        E->>G: defaults only
        E->>DB: commit
        API-->>UI: 200, usage counts
    else timeout
        E->>G: previous bytes
        API-->>UI: 502 with Traefik's error; defaults unchanged
    end
```

## Code tour

1. `internal/store/migrations/0006_m8_domains.sql`, `internal/store/apps.go`: state columns, `Domain.Routed`, `ReplaceDomains`, `SetDomainState`, `DomainOwner`, `ListDomainHosts`.
2. `internal/traefik/render.go`: one router per host, `Pending` domains skipped, strip prefix once.
3. `internal/traefik/certs.go`: `ReadCertificates`, `ExpiringSoon` (1/6), `ACMEErrors`, `PlainReason`, `LastConfigError`.
4. `internal/deploy/route.go`: `RouteSpecFor`, `writeRouteWith`, `ApplyRoute`, `SyncApp`, `DomainStatusOf`.
5. `internal/deploy/switch.go`, `internal/reconciler/switch.go`: the old route copies removed.
6. `internal/access/dns.go`: `PointsHere`, `LookupFor` (DEC-44); `cmd/dermaga/main.go`: wiring and the watcher.
7. `internal/server/domains.go`: the three routes, validation, status view, hook domain certificate, warnings.
8. `internal/doctor/doctor.go`: `certificates` and `dns resolver` checks.
9. `ui/src/lib/components/DomainsTab.svelte`, `ui/src/lib/api.ts`: the tab (mockup A) and its client calls; `HookDomainForm.svelte`, `routes/+page.svelte`: certificate line and warnings.

M8b, in reading order:

10. `internal/store/migrations/0007_m8_routing.sql`, `internal/store/apps.go`: `AppRouting`, `DefaultRouting`, `SetAppRouting`, decoding in `scanApp`.
11. `internal/traefik/spec.go`, `render.go`, `validate.go`: `DefaultHeaders`, `GlobalSpec`, `RenderGlobal` (defaults, `noop`, global verify router), the app chain in `RenderApp`, `validateHeaders`, `BasicAuthCost`.
12. `internal/deploy/defaults.go`: `Defaults`, `ApplyDefaults`, `SyncGlobal`; `route.go`: `headerSpecOf`, `middlewareSpecOf`, `ApplyRoute(…, routing, …)`, `noteSyncError`.
13. `internal/server/routing.go`: the five routes, `validateHeaderRows`, `buildMiddleware`, the defaults handler; `apps.go`: new apps take the default limits.
14. `ui/src/lib/components/HeaderListEditor.svelte` (shared rows), `RoutingTab.svelte` (mockup A, Save per section), `DefaultsSettings.svelte`; `ui/src/lib/api.ts`: `putChecked` and the five calls.

## Decisions & deviations

- DEC-38–DEC-44 accepted by the owner (2026-11-27), DEC-38 extended with the failed-order rule after the retry spike.
- Router names changed from `app-<name>` (one router) to `app-<name>-host-<n>` / `app-<name>-redirect-<n>`; `LiveRelease` reads the service, so recovery is unaffected.
- The reconciler still writes only missing route files; outdated ones are rewritten by the watcher with proof, so a broken render can never freeze Traefik at start.
- No static Traefik config change in M8a, so the VM's `traefik.yml` (made foreign by `setup_pebble.sh`) does not block the upgrade.
- Nothing done as root.
- M8b: DEC-45 (proof of `00-global.yml` through its own verify router; a default that is off is an empty chain), from the spike above.
- M8b: the reconciler still writes `00-global.yml` only when it is missing, with the built-in defaults; `SyncGlobal` corrects it with proof within a minute. Routes the reconciler writes before that inline the built-in value for any `default-*` name the current file lacks (rc.4, Finding 11).
- rc.5: DEC-46 (app lock holder kinds, panel wait for the watcher's proof: 2 s in rc.5, 4 s and an 8 s route timeout in rc.6 after Finding 14).
- rc.5 run: Traefik was frozen again through `01-hook-domain.yml` for 72 s (19:06:55–19:08:07, bytes restored exactly); testapp's route was made outdated three times (router `app-testapp-host-0` renamed) so the watcher would rewrite it, each time rewritten by the watcher with proof.
- rc.3 run: Traefik was frozen by making dermaga's own `01-hook-domain.yml` invalid for 36 s (bytes saved and restored exactly): `00-global.yml` and app routes are now synced by the watcher every minute and would undo a freeze made with them. Pebble was disconnected from network `web` twice and reconnected; Traefik was restarted once on purpose for the no-client case (test environment, no load running). A temporary Traefik ran on the VM for REL-8 (`/tmp` dir, removed).
- M8b: basic-auth passwords are hashed by the server at cost 5 and never returned; the panel shows a generated password once.

## Suggested commits (M8a)

`scripts/check-commits tmp/evidence/M8/commits-m8a.plan`:

```text
PASS static checks: 7 commits, 51 paths
PASS commit 1: feat(traefik): give every host its own router and read cert status
PASS commit 2: feat(store): store DNS and certificate state per domain
PASS commit 3: feat(deploy): apply route changes with proof and gate domains on DNS
PASS commit 4: feat(doctor): warn about expiring certificates and the test resolver
PASS commit 5: feat(api): add domain routes and certificate status
PASS commit 6: feat(ui): add the Domains tab and certificate warnings
PASS commit 7: docs: record the M8a design and local evidence
```

## Suggested commits (rc.1 VM run and rc.2 fixes)

`scripts/check-commits tmp/evidence/M8/commits-m8a-rc2.plan`:

```text
PASS static checks: 4 commits, 21 paths
PASS commit 1: fix(traefik): name short expiries and unknown ACME accounts plainly
PASS commit 2: fix(api): answer route changes before the panel's write timeout
PASS commit 3: test(vm): run Pebble with real validation and a test DNS
PASS commit 4: docs: record the M8a VM run on v0.8.0-rc.1
```

## Suggested commits (rc.2 VM run and its fixes)

`scripts/check-commits tmp/evidence/M8/commits-m8a-rc3.plan`:

```text
PASS static checks: 3 commits, 7 paths
PASS commit 1: fix(traefik): say when the server cannot reach the certificate authority
PASS commit 2: test(vm): leave nothing behind after setup_pebble.sh down
PASS commit 3: docs: record the M8a VM run on v0.8.0-rc.2
```

## Suggested commits (M8b)

`scripts/check-commits tmp/evidence/M8/commits-m8b.plan`:

```text
PASS static checks: 6 commits, 49 paths
PASS commit 1: feat(store): keep each app's headers and middleware
PASS commit 2: feat(traefik): render server defaults once and reference them
PASS commit 3: feat(deploy): prove headers, middleware and defaults through Traefik
PASS commit 4: feat(api): add headers, middleware and server defaults routes
PASS commit 5: feat(ui): add the Headers & Middleware tab and Settings defaults
PASS commit 6: docs: record the M8b design and local evidence
```

## Suggested commits (rc.3 VM run and rc.4 fixes)

`scripts/check-commits tmp/evidence/M8/commits-m8b-rc4.plan`:

```text
PASS static checks: 4 commits, 12 paths
PASS commit 1: fix(reconciler): never route to a server default 00-global.yml lacks
PASS commit 2: fix(traefik): name CA failures and ignore request errors in reasons
PASS commit 3: test(vm): check default references in the demo-state invariants
PASS commit 4: docs: record the M8b VM run on v0.8.0-rc.3
```

## Suggested commits (rc.4 VM run)

`scripts/check-commits tmp/evidence/M8/commits-m8b-rc4-run.plan`:

```text
PASS static checks: 1 commits, 4 paths
PASS commit 1: docs: record the M8b VM run on v0.8.0-rc.4
```

## Suggested commits (rc.5)

`scripts/check-commits tmp/evidence/M8/commits-m8b-rc5.plan`:

```text
PASS static checks: 2 commits, 12 paths
PASS commit 1: fix(deploy): name who holds the app lock and wait for the watcher
PASS commit 2: docs: record the app lock fix for v0.8.0-rc.5
```

## Suggested commits (rc.5 VM run and rc.6)

`scripts/check-commits tmp/evidence/M8/commits-m8b-rc6.plan`:

```text
PASS static checks: 2 commits, 8 paths
PASS commit 1: fix(deploy): wait long enough for a real watcher route proof
PASS commit 2: docs: record the rc.5 VM run and the rc.6 wait
```

## Suggested commits (rc.6 VM run and release 0.8.0)

`scripts/check-commits tmp/evidence/M8/commits-v080.plan`:

```text
PASS static checks: 1 commits, 4 paths
PASS commit 1: docs: record the rc.6 VM run and release 0.8.0
```
