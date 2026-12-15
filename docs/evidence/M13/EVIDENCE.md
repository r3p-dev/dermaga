# Evidence: M13 (0.12.0) — UI shell

Commit under review: `7e8defc` (dirty: M13a working tree on `m13-ui`). Checkpoint: M13a.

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
| M13b: `/apps/[id]/*` polish, Playwright e2e + axe light/dark + keyboard walk, `dermaga-vm` smoke check | NOT RUN | — | Deferred to M13b |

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
```

## Code tour (M13a)

1. `docs/PLAN.md`: recorded M12 confirmation (`v0.11.0`, 2026-12-15) and set M13 (`0.12.0`) as active milestone with M13a/M13b checkpoints.
2. `docs/PRD/install-and-access.md`: one-time owner-approved wording update for `INST-13`, `LAP-3` (`Settings → General`), and `ADM-5` (`Settings → Sessions`).
3. `docs/DEPENDENCIES.md` & `ui/package.json` / `ui/bun.lock`: pinned `bits-ui` `2.24.1`, `tailwind-variants` `3.3.0`, `@lucide/svelte` `1.92.0`, `clsx` `2.1.1`, `tailwind-merge` `3.7.3`, `@fontsource-variable/geist` `5.3.1`, `@fontsource-variable/geist-mono` `5.3.1`; dropped unused `@internationalized/date`.
4. `ui/src/app.html` & `ui/src/app.css`: removed Google Fonts CDN links; imported self-hosted `@fontsource-variable/geist` and `@fontsource-variable/geist-mono`.
5. `ui/src/lib/components/ui/*`: canonicalized Tailwind v4 utility classes to pass `bun run lint:tailwind`.
6. `ui/src/routes/+layout.svelte`, `AppSidebar.svelte`, `CommandPalette.svelte`, `ProjectsTable.svelte`, `DeploymentsTable.svelte`, `+page.svelte`, `deployments/+page.svelte`, `ServiceWizard.svelte`: stripped `ui/src/lib/mocks/*` and unimplemented `/projects/*`, `/databases/*`, `/apps/[id]/volumes` routes/tabs; wired global pages and `Cmd/Ctrl+K` solely to existing APIs.
7. `ui/src/lib/components/organisms/settings/GeneralSettings.svelte`: added `LAP-3` SSH recovery tunnel block next to Panel domain.
8. `ui/src/routes/system/+page.svelte` & `ui/src/routes/audit-logs/+page.svelte`: added client-side redirects to `/server` and `/activity`.

## Decisions & deviations

- **Why `-s ours` merge of `8417ef6` was used instead of `git revert`:** `8417ef6` (on `main`) reverted `55f7cdb`, which was already an ancestor of `m13-ui`. Running `git merge -s ours 8417ef6` on `m13-ui` recorded `8417ef6` as merged while preserving all `ui/` files from `55f7cdb` and `f669a99`, and then `git merge main` (`v0.11.0`) brought in all non-`ui/` M12d commits cleanly with zero conflicts.
- **Self-hosted Geist fonts (`NFR-8`, `SEC-23`, `PNL-2`):** bundled `@fontsource-variable/geist` and `@fontsource-variable/geist-mono` (OFL-1.1) locally so the panel makes zero external requests and CSP stays unchanged.
- **Scope check on `/deployments`, `/domains`, and `Cmd/Ctrl+K`:** all three use existing API routes (`listApps`, `getApp`, `getDomains`) with no new backend endpoints.

## Known limitations / deferred to M13b

- `/apps/[id]/*` workspace tabs, phone/tablet responsive polish, Playwright e2e selector updates, `@axe-core/playwright` light/dark audits, keyboard walk, `ARCHITECTURE.md` §3 update, and `dermaga-vm` visual check run in M13b.
