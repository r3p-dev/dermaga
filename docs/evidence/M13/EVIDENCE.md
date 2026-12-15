# Evidence: M13 (0.12.0) — UI shell

Commit under review: `4702d29` (clean `origin/m13-ui` HEAD; `dermaga version v0.11.0-17-g4702d29`). Checkpoints: M13a (`81dedcc..00f2c77`) and M13b (`6c8aca1..4702d29`).

## Task 1: `dermaga-vm` reboot check (pre-M13)

After `testapp.dermaga.test`'s 1-hour ACME hold-off from M12d expired and Pebble issued its certificate (`acme.json` held both `panel.dermaga.test` and `testapp.dermaga.test`), the VM was rebooted with `sudo -S reboot` per `docs/SETUP.md` §3.2 without any manual recovery steps afterwards.

- **Result:** **VM-only condition in M12d, not a product bug on normal reboot with issued certificates.**
- Both `https://testapp.dermaga.test/health` and `https://panel.dermaga.test/` returned `HTTP 200 SSL:0` before and immediately after reboot (`uptime -s: 2026-12-15 09:57:46`).
- All user units (`dermaga.service`, `traefik.service`, `traefik-http.socket`, `traefik-https.socket`, `hook-relay.service`, `app-testapp-r2.service`) came up `active`, `network-online.target` reached active at `09:57:51 UTC` (total boot `5.576s`), and `rootless-netns` `enp1s0` came up with `192.168.122.217/24` (not link-local `169.254.2.1`), even with the non-systemd test containers (`pebble`, `pebble-dns`, `dermaga-test-dns`) exited.

### task1-vm-reboot-cert.log

```text
before testapp: HTTP 200 SSL:0
before panel: HTTP 200 SSL:0
=== REBOOTING ===
[sudo] password for server: SSH back in 14s
=== AFTER REBOOT (no manual steps) ===
uptime -s: 2026-12-15 09:57:46
dermaga.service: active
traefik.service: active
traefik-http.socket: active
traefik-https.socket: active
hook-relay.service: active
app-testapp-r2.service: active
2: enp1s0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 65520 qdisc fq state UNKNOWN group default qlen 1000
    inet 192.168.122.217/24 metric 100 brd 192.168.122.255 scope global enp1s0
Startup finished in 2.861s (kernel) + 2.714s (userspace) = 5.576s
after testapp: HTTP 200 SSL:0
after panel: HTTP 200 SSL:0
# Exit: 0
```

## M13a Acceptance criteria

| Criterion (req ID) | Status | Log file | Excerpt (≤20 lines) |
| --- | --- | --- | --- |
| Task 1: `dermaga-vm` reboot keeps `https://testapp.dermaga.test` serving | PASS | `tmp/evidence/M13/logs/task1-vm-reboot-cert.log` | see above |
| `SEC-20`, `NFR-8`: npm registry query for pinned UI deps & self-hosted Geist fonts | PASS | `tmp/evidence/M13/logs/npm-deps-query.log` | see below |
| `make check` (Svelte check, Tailwind canonical lint, Prettier, Go lint/test/vulncheck/build-all/policy/shellcheck) | PASS | `tmp/evidence/M13/logs/m13a-make-check.log` | see below |
| CI-mirroring container Go tests + `-race` as user `server` (`localhost/dermaga-ci:latest`) | PASS | `tmp/evidence/M13/logs/m13a-ci-container-go.log` | see below |
| M13b: `make check` after final M13b edits | PASS | `tmp/evidence/M13/logs/m13b-make-check.log` | `ok ui/lint/test/vulncheck/build-all/policy/shellcheck`, Exit: 0 |
| M13b: CI-mirroring container Go tests + `-race` as user `server` (`localhost/dermaga-ci:latest`) | PASS | `tmp/evidence/M13/logs/m13b-ci-container-go.log` | All Go packages + `-race` (`server`, `deploy`, `update`) pass, Exit: 0 |
| M13b: Playwright e2e + `@axe-core/playwright` light/dark + keyboard walk (Chromium, `CI=1`) | PASS | `tmp/evidence/M13/logs/m13b-test-browser-chromium.log` | `24 passed (41.2s)`, 79 screenshots captured, Exit: 0 |
| M13b: `dermaga-vm` binary swap & Traefik impact (`SETUP` §6.3) | PASS | `tmp/evidence/M13/logs/m13b-vm-upgrade.log` | `60 × 200, 0 errors`, `Traefik restarted: no`, Exit: 0 |
| M13b: `dermaga-vm` live HTTPS walk (`https://panel.dermaga.test`, `v0.11.0-17-g4702d29`, 20 views, 1280 & 375, light & dark, basic-auth + rollback preview) | PASS | `tmp/evidence/M13/logs/m13b-vm-walk.log` | `External requests: 0`, `CSP console errors: 0`, `Other console/page errors: 0`, 14 screenshots, Exit: 0 |
| M13b: `make release RELEASE_TAG=v0.12.0` in CI container (`localhost/dermaga-ci:latest` as `server`) | PASS | `tmp/evidence/M13/logs/m13b-ci-release.log` | `bin/dermaga-linux-{amd64,arm64}`, `checksums.txt`, `release-notes.md` (`[0.12.0]`), Exit: 0 |

### npm-deps-query.log

```text
2026-12-15T18:05:48+07:00
bits-ui 2.24.1 MIT deprecated=None
tailwind-variants 4.1.0 MIT deprecated=None
@lucide/svelte 1.92.0 ISC deprecated=None
clsx 2.1.1 MIT deprecated=None
tailwind-merge 3.7.3 MIT deprecated=None
@fontsource-variable/geist 5.3.1 OFL-1.1 deprecated=None
@fontsource-variable/geist-mono 5.3.1 OFL-1.1 deprecated=None
=== tailwind-variants 3.x ===
tailwind-variants@3.3.0 3.3.0 MIT deprecated=None
```

### m13a-make-check.log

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

### m13a-ci-container-go.log

```text
ok  	dermaga/install	34.594s
ok  	dermaga/internal/access	2.313s
ok  	dermaga/internal/builder	0.008s
...
ok  	dermaga/internal/webhook	0.024s
# Exit: 0
```

## Run & view

```bash
cd ui && bun install --frozen-lockfile
make check
cd ui && EVIDENCE_MILESTONE=M13 CI=1 bun x playwright test --project=chromium
```

## M13b screenshots (Chromium, `tmp/evidence/M13/screenshots/`)

| Screenshot | Route / State | Width | Theme | Notes |
| --- | --- | --- | --- | --- |
| `dashboard-desktop-light.png` | `/` (`Projects`) | 1280 | light | Sidebar + 2FA banner + 4 stat cards (`v0.11.0-6-g00f2c77-dirty`, no `vv`) + empty state |
| `dashboard-narrow-dark.png` | `/` (`Projects`) | 375 | dark | Mobile TopBar, stacked 2FA banner (`Not now` / `Enable 2FA` below text), zero horizontal overflow |
| `m4b-settings-general-light-desktop.png` | `/settings` | 1280 | light | Settings sub-nav, Panel domain, `LAP-3` Recovery tunnel (SSH), Appearance |
| `m6b-app-settings-dark-narrow.png` | `/apps/[id]/advanced` | 375 | dark | App header (`Restart` / `Redeploy`), scrollable tabs, `Build & run` form |
| `activity-desktop-light.png` | `/activity` | 1280 | light | Audit log table with Origin/App/Time filters |
| `vm-login-1280-light.png` | `https://panel.dermaga.test/login` | 1280 | light | Live VM sign-in card with self-hosted Geist font |
| `vm-login-375-dark.png` | `https://panel.dermaga.test/login` | 375 | dark | Live VM mobile sign-in screen with zero horizontal overflow |
| `vm-dashboard-1280-light.png` | `https://panel.dermaga.test/` | 1280 | light | Full-width dashboard showing `v0.11.0-17-g4702d29`, `Database: healthy`, and `testapp` |
| `vm-dashboard-375-dark.png` | `https://panel.dermaga.test/` | 375 | dark | Mobile dashboard with stacked 2FA banner and stat cards |
| `vm-server-1280-light.png` | `https://panel.dermaga.test/server` | 1280 | light | Full-width Server versions, CPU/RAM metrics, and 5-category disk breakdown |
| `vm-server-375-dark.png` | `https://panel.dermaga.test/server` | 375 | dark | Mobile Server page with wrapping key/value rows and zero overflow |
| `vm-settings-general-1280-light.png` | `https://panel.dermaga.test/settings` | 1280 | light | Settings → General with `panel.dermaga.test`, `LAP-3` SSH tunnel, and Appearance |
| `vm-settings-general-375-dark.png` | `https://panel.dermaga.test/settings` | 375 | dark | Mobile Settings → General with scrollable sub-navigation |
| `vm-app-overview-1280-light.png` | `https://panel.dermaga.test/apps/<id>` | 1280 | light | Full-width `testapp` Overview tab (Green slot, live resources, Details) |
| `vm-app-overview-375-dark.png` | `https://panel.dermaga.test/apps/<id>` | 375 | dark | Mobile `testapp` Overview tab with action buttons and stacked cards |
| `vm-app-advanced-1280-light.png` | `https://panel.dermaga.test/apps/<id>/advanced` | 1280 | light | `testapp` Advanced tab (`Build & run`, `Watch paths`, `Headers & Middleware`, Danger zone) |
| `vm-command-palette-1280-dark.png` | `https://panel.dermaga.test/` (`Ctrl+K`) | 1280 | dark | Command Palette listing `testapp` and global navigation routes |
| `vm-rollback-preview-1280-light.png` | `https://panel.dermaga.test/apps/<id>/deployments` | 1280 | light | Rollback preview dialog (`Target commit fba0883`, `Env changes 0`, push notice) |
| `vm-basic-auth-saved-1280-light.png` | `https://panel.dermaga.test/apps/<id>/advanced` | 1280 | light | Middleware saved banner after adding Basic Auth user `smokeuser` with generated password |

## Code tour (M13a)

1. `docs/PLAN.md`: recorded M12 confirmation (`v0.11.0`, 2026-12-15) and set M13 (`0.12.0`) as active milestone with M13a/M13b checkpoints.
2. `docs/PRD/install-and-access.md`: one-time owner-approved wording update for `INST-13`, `LAP-3` (`Settings → General`), and `ADM-5` (`Settings → Sessions`).
3. `docs/DEPENDENCIES.md` & `ui/package.json` / `ui/bun.lock`: pinned `bits-ui` `2.24.1`, `tailwind-variants` `3.3.0`, `@lucide/svelte` `1.92.0`, `clsx` `2.1.1`, `tailwind-merge` `3.7.3`, `@fontsource-variable/geist` `5.3.1`, `@fontsource-variable/geist-mono` `5.3.1`; dropped unused `@internationalized/date`.
4. `ui/src/app.html` & `ui/src/app.css`: removed Google Fonts CDN links; imported self-hosted `@fontsource-variable/geist` and `@fontsource-variable/geist-mono`.
5. `ui/src/lib/components/ui/*`: canonicalized Tailwind v4 utility classes to pass `bun run lint:tailwind`.
6. `ui/src/routes/+layout.svelte`, `AppSidebar.svelte`, `CommandPalette.svelte`, `ProjectsTable.svelte`, `DeploymentsTable.svelte`, `+page.svelte`, `deployments/+page.svelte`, `ServiceWizard.svelte`: stripped `ui/src/lib/mocks/*` and unimplemented `/projects/*`, `/databases/*`, `/apps/[id]/volumes` routes/tabs; wired global pages and `Cmd/Ctrl+K` solely to existing APIs.
7. `ui/src/lib/components/organisms/settings/GeneralSettings.svelte`: added `LAP-3` SSH recovery tunnel block next to Panel domain.

## Code tour (M13b)

1. **Redirect removal & route renames:** deleted `ui/src/routes/system/+page.svelte` and `ui/src/routes/audit-logs/+page.svelte` (old paths now 404); updated `internal/server/system.go` (`Href: "/server"`), `internal/server/types.go` (`for /server`), regenerated `ui/src/lib/types/api.ts`, and updated `docs/OPERATIONS.md` (`/server`), `AppSidebar.svelte`, `+layout.svelte`, and `UpdatesSettings.svelte` (`/activity`).
2. **UI shell & narrow-viewport polish:** fixed `2FA` banner flex stacking on `375px` (`ui/src/routes/+layout.svelte`), `vv` version prefix & `TLS-4` `certificate_warnings` (`ui/src/routes/+page.svelte`), `375px` horizontal overflow in `KeyValueRow.svelte` / `ServerMetrics.svelte`, and button contrast + instant opacity (`button.svelte`: `transition-colors`, `hover:bg-primary/90`).
3. **App pages & Settings polish:** fixed `WIZ-3` missing-Containerfile banner & `runInspect` error handling (`ServiceWizard.svelte`), `PNL-1` panel-domain guard & `res.fields` errors (`DomainsManager.svelte`), `SEC-9` short-value warning (`EnvEditor.svelte`), `RollbackDialog.svelte` / `RedeployDialog.svelte` alerts & memory-check disable, `GeneralSettings.svelte` `GHA-9` webhook URL, `SecuritySettings.svelte` `ADM-4` note, `GitHubSettings.svelte` `GHA-1` / `APP-8` / `DISCONNECT` confirm, `UpdatesSettings.svelte` live polling + `vv` fix, `DefaultsSettings.svelte` / `HeaderListEditor.svelte` / `apps/[id]/+page.svelte` switch `aria-label`s.
4. **Tests & docs:** updated 13 Playwright suites (`a11y.test.ts`, `apps.test.ts`, `domains.test.ts`, `env-mask.test.ts`, `github.test.ts`, `layout.test.ts`, `panel.test.ts`, `push.test.ts`, `rollback.test.ts`, `routing.test.ts`, `settings.test.ts`, `system.test.ts`, `updates.test.ts`); updated `docs/ARCHITECTURE.md` §3 (`Frontend (ui/)`) and `docs/PLAN.md`.

## Decisions & deviations

- **Why `-s ours` merge of `8417ef6` was used instead of `git revert`:** `8417ef6` (on `main`) reverted `55f7cdb`, which was already an ancestor of `m13-ui`. Running `git merge -s ours 8417ef6` on `m13-ui` recorded `8417ef6` as merged while preserving all `ui/` files from `55f7cdb` and `f669a99`, and then `git merge main` (`v0.11.0`) brought in all non-`ui/` M12d commits cleanly with zero conflicts.
- **Self-hosted Geist fonts (`NFR-8`, `SEC-23`, `PNL-2`):** bundled `@fontsource-variable/geist` and `@fontsource-variable/geist-mono` (OFL-1.1) locally so the panel makes zero external requests and CSP stays unchanged.
- **Scope check on `/deployments`, `/domains`, and `Cmd/Ctrl+K`:** all three use existing API routes (`listApps`, `getApp`, `getDomains`) with no new backend endpoints.
- **CI `pull_request` trigger:** checked `.github/workflows/ci.yml`; `on.pull_request.branches` already includes `[main]` with no branch `if:` filter, so a PR from `m13-ui` to `main` already runs both `check` and `browser` jobs without changing `ci.yml`.
- **Remaining `/system` and `/audit-logs` grep hits:** after removing the redirect pages, active code/docs contain zero old UI route references except the descriptive comment in `ui/e2e/panel.test.ts:187` (`old /audit-logs path is removed`). Remaining hits in `internal/`, `ui/src/lib/api.ts`, and `ui/e2e/system.test.ts` are backend `/api/system*` endpoints; hits in `install/` and `AGENTS.md`/`SETUP.md` are `/etc/systemd/system` or `qemu:///system`; hits in `CHANGELOG.md`, `docs/PLAN.md` (M9b summary), and `docs/evidence/M0..M9,UI/EVIDENCE.md` are historical records.

## Known limitations

- **Playwright `firefox` and `webkit` projects:** M13b ran `--project=chromium` (24 passed); `firefox` and `webkit` were not run in M13b (`--project=chromium` matches CI `browser` job / M10 decision).
