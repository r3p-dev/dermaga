# Evidence: M12 (0.11.0) — Install and access

Commit under review: M12a, working tree over `1c9df02`; checkpoint: M12a local part done (code, unit and
integration tests, `make check`, browser suite). No VM run yet: the run from `fresh` with Pebble is M12b and needs
a committed binary and the owner's approval of each snapshot revert. Logs are in `tmp/evidence/M12/logs/`
(gitignored), written by `scripts/evidence-run M12 <name> -- <cmd>`.

## M12a summary

| Item | Status | Where |
| --- | --- | --- |
| Spikes 1–3 (fail2ban journal, forwarded headers, ACME order after an unreachable CA) | done, reported before code | §Spikes |
| Red first: new tests fail against the old tree | RED as expected | `m12a-red-go.log` (build), `m12a-red-install.log`, `m12a-red-server.log` |
| `PNL-1`: `panel.sock` answers nothing before an admin password exists | PASS | `TestPanelSocket_AnswersNothingBeforeAdminPassword_PNL1` |
| `PNL-1`: Host must be the panel domain; `Origin` must be `https://<panel domain>`; `__Host-` cookie with `Secure` | PASS | `TestPanelSocket_OnlyPanelDomainHost_PNL1`, `…OriginMustBeHTTPSPanelDomain_PNL1`, `…SecureHostCookie_PNL1` |
| `PNL-1`: `01-panel.yml` written only with proof through the verify router | PASS | `TestSyncPanel_WrittenWithProof_PNL1` |
| `PNL-1`: the route through the pinned Traefik: spoofed `X-Real-Ip`/`X-Forwarded-For` never reach the daemon; CSP and STS set; login 10 × 200 then 429 | PASS, with a negative control | `m12a-panel-through-traefik.log` |
| `PNL-1`: certificate ordered again after the CA was unreachable, then reachable | PASS | `TestSyncPanel_ReRequestsCertificate_CAUnreachableThenReachable` |
| `PNL-2`: CSP lists the SHA-256 of every inline script of the embedded build | PASS | `TestPanelCSPHashesInlineScripts_PNL2` |
| `HOST-8`: failed logins log `dermaga: panel login failed from <ip>` with the client address from Traefik, `::ffff:` removed | PASS | `TestPanelSocket_FailedLoginLineUsesRealIP_HOST8` |
| `ADM-2`: the daemon's login backoff is keyed by that address on the socket; loopback ignores `X-Real-Ip` (`LAP-1`) | PASS | `TestPanelSocket_RateLimitKeyedByRealIP_ADM2`, `TestLoopback_IgnoresXRealIP_LAP1` |
| `GHA-9` (part): `/hooks/github-app` on the panel domain and on the old hook domain | PASS | `TestPanelSocket_WebhookOnPanelAndLegacyHookDomain_GHA9` |
| Setup mode, setup token and `/setup` removed | PASS | `TestSetupModeRemoved`; `ui/src/routes/setup/` deleted |
| Relay targets `panel.sock`; relay wanted when a panel domain is set; `traefik.yml` has the ACME e-mail and no forwarded-headers trust | PASS | quadlet golden file, `TestReconcile_RelayForPanelDomain_PNL1`, `TestReconcile_StaticACMEEmailNoForwardedHeaders_PNL1` |
| `INST-13`: installer checks A/AAAA through the release binary's `check-domain` before any change; `--domain`; a re-run keeps the domain | PASS | `TestCLICheckDomain_INST13`, `TestInstallDomainFlagAndRerunKeepsDomain_INST13`, refusal cases in `TestInstallRefusesBeforeChanging` |
| `INST-14`: one password (≥ 12) for sudo and the panel, from the terminal or `PANEL_PASSWORD_FILE` (deleted after reading), never in argv or the environment; a re-run asks for no password that exists | PASS | `TestInstallPanelDomainAndOnePassword_INST13_INST14`, `TestInstallPasswordPrompt_INST14`, `TestCLIInstallState_INST14` |
| DEC-44: `DNS_RESOLVER` / `ACME_CA` are test-only, with a warning, written to `90-test-dns.conf` | PASS | `TestInstallTestOnlyResolverAndCA_DEC44` |
| `ADM-4`, `ADM-7`: 2FA banner links to Settings → Security; panel password text; minimum 12 | PASS | `ui/e2e/settings.test.ts`, `m12a-test-browser-2.log` |
| `LAP-1`: the laptop command names the panel domain and the tunnel for recovery | PASS | `TestLaptopCommandNamesPanelDomain_LAP1` |
| `make check` | PASS (first run FAIL: staticcheck, an unused function; removed) | `m12a-make-check-1.log`, `m12a-make-check-2.log`, `m12a-make-check-3.log` |
| Browser suite | PASS (first run FAIL: the banner link did not switch the tab while already on Settings; fixed) | `m12a-test-browser-1.log`, `m12a-test-browser-2.log`, `m12a-test-browser-ci.log` (CI=1, 41 passed) |
| VM run from `fresh`, fail2ban jail, upgrade from rc.6 | NOT RUN: M12b | — |

## Spikes (2026-12-13, before any M12 code)

Ad-hoc runs, reported to the owner before the code; the proofs that matter are repeated as tests above or in
the M12b VM run.

1. **fail2ban and the user unit's journal** (`dermaga-vm`, read-only, no sudo). fail2ban 1.1.0 defaults to
   `SYSTEM_ONLY` journal flags (`filtersystemd.py`), which skips user journals: 0 entries with the default,
   13 with `journalflags = 1` and `_SYSTEMD_USER_UNIT=dermaga.service _UID=<uid>`. The jail (M12b) uses those.
   The proof with the real fail2ban needs root and is part of the M12b VM run.
2. **Forwarded headers** (pinned `traefik:v3.7.20`). Without `forwardedHeaders.trustedIPs` Traefik replaces
   client-supplied `X-Forwarded-For` and `X-Real-Ip` with the TCP peer; with `trustedIPs` the spoofed values
   pass. On the VM the socket-activated Traefik owns the accepted socket and sees the real peer as an
   IPv4-mapped address (hence the unmapping). Repeated as the integration test
   `TestPanelRouteThroughTraefik_PNL1` (opt-in, `DERMAGA_TRAEFIK_IT=1`), with the same negative control.
3. **ACME after an unreachable CA.** Traefik started while its CA was unreachable logs
   `Unable to obtain ACME certificate for domains … cannot get ACME client get directory` (the line carries
   `domains`, so `traefik.ACMEErrors` reads it) and keeps the default certificate after the CA comes back; a
   renamed router orders again within 30 s. Hence DEC-53 (4). Python 3.13.5 and the `debian` user exist on the
   VM as it is now; still to be confirmed after a revert to `fresh` (M12b).

## Findings

- **`sniStrict` refuses TLS until a certificate exists.** The first integration run failed at the TLS handshake
  (the CA in the test is unreachable on purpose); the test now adds a self-signed certificate through the file
  provider. On a server this means the panel domain gives a TLS error, not a page, until the first certificate:
  the recovery path is the tunnel (`LAP-1`).
- **The old e2e teardown flake** (`ENOTEMPTY` on `/tmp/dermaga-setup-e2e-*`, CI run 48056712983 for `b66bc1e`)
  is gone with the setup page; no fix was made.
- **Version string of dev builds**: an untagged build between the `v1.0.0-rc.*` tags and the first `v0.11` tag
  describes itself as `v1.0.0-rc.6-N-g…` and is offered no 0.x update (versioning D, DEC-52).

## CI fixes before M12a (already pushed)

- a11y title race reproduced red (`a11y-title-race-red.log`, session answer delayed 1.5 s), green 3/3 on Firefox
  and once on Chromium with `CI=1`.
- Go 1.27.5: `govulncheck-go1.27.5.log` "No vulnerabilities found."
- Installer reads `sshd -T` keywords in any case (OpenSSH 10.6); the new case was red against the old installer.
- `check-commits-ci-fixes.log`: 4/4 PASS.

## Known limits carried to M12b

- On a fresh install, Connect GitHub still requires the hook domain (GitHub URLs move to the panel domain in M12b,
  `GHA-9`).
- Changing the panel domain (Settings → Panel, M12b) must reset `panel_cert_requested_at`.
- A panel domain is not yet refused as an app domain.
- Servers upgraded from rc.6 keep unused `setup_token_*` rows in `settings`; harmless, nothing reads them.
