# Plan

Milestones in order. **Slow, reviewable progress**: each milestone is small enough to review the
screens, read the code and understand how it works in one sitting. The implementer stops after every
milestone and waits for confirmation (`AGENTS.md` "Milestone loop"). A milestone that grows is split into
checkpoints (`M6a`, `M6b`, …), each with its own stop.

Requirement IDs refer to `docs/PRD/` and `docs/ARCHITECTURE.md` §1.2. In M0 the implementer completes
the **acceptance criteria** (by requirement ID) and adds an **hour estimate** to every milestone below,
and may propose a different split; the plan is final once approved.

**v1.0.0 scope** (`docs/PRD/summary.md` §7): web UI only, GitHub App only, stateless apps, blue-green
deploys, domains with automatic HTTPS, headers and middleware, server care and updates. Databases come
earlier, in 0.15.0 (M16); scheduled backups later.

**Direction change (owner, 2026-12-13, DEC-52):** the first goal is umimaclean live on dermaga, following
Dokploy's feature set and UI structure. M11 is **paused, not reverted** (every committed fix stays; its REL
run moves to the hardening milestone before any 1.0). Versions go back to 0.x: M12 is `0.11.0`. M12–M18
below; later, not planned yet: scheduled backups and restore, monitoring charts, notifications,
templates, an environments UI, hardening with the REL run.

| #   | Version | Milestone                                         | Status            | Confirmed                                                                                                                                                                       | Hours   |
| --- | ------- | ------------------------------------------------- | -----------       | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| M0  | –       | Spikes and plan                                   | completed         | yes: confirmed by owner, 2026-11-17 (next milestone started)                                                                                                                    | 28      |
| M1  | 0.1.0   | Foundation: daemon, login, panel shell            | completed         | yes: confirmed by owner, 2026-11-17 (owner tags v0.1.0–v0.1.4; M2 started)                                                                                                      | 36      |
| M2  | 0.2.0   | Generators and reconciliation                     | completed         | yes: confirmed by owner, 2026-11-17 (owner tags v0.2.0, v0.2.1; M3 started)                                                                                                     | 28      |
| M3  | 0.3.0   | Installer, hardening, lockout guard               | completed         | M3a yes: confirmed by owner, 2026-11-17 (owner tags v0.3.0-rc, v0.3.0-rc.2; M3b started); M3b yes: confirmed by owner, 2026-11-25 (owner tags v0.3.0-rc.3, v0.3.0-rc.4, v0.3.0) | 24      |
| M4  | 0.4.0   | First-run setup and panel access                  | completed         | M4a yes: confirmed by owner, 2026-11-25 (v0.4.0-rc.1); M4b yes: confirmed by owner, 2026-11-25 (owner tags v0.4.0-rc.2 [superseded], v0.4.0-rc.3, v0.4.0) | 20      |
| M5  | 0.5.0   | Connect GitHub                                    | completed         | M5a yes: confirmed by owner, 2026-11-25; M5b yes: confirmed by owner, 2026-11-25 (v0.5.0-rc.1, v0.5.0)                                                                       | 28      |
| M6  | 0.6.0   | First deploy: wizard, build, env, logs            | completed         | yes: confirmed by owner, 2026-11-26 (v0.6.0-rc.1–v0.6.0-rc.3, v0.6.0)                                                                                                          | 36      |
| M7  | 0.7.0   | Zero downtime: push-to-deploy, redeploy, rollback | completed         | yes: confirmed by owner, 2026-11-27 (v0.7.0-rc.1–v0.7.0-rc.5, v0.7.0) | 32      |
| M8  | 0.8.0   | Domains, HTTPS, headers, middleware               | completed         | yes: confirmed by owner, 2026-12-01 (v0.8.0-rc.1–v0.8.0-rc.6, v0.8.0)                                                                                                           | 30      |
| M9  | 0.9.0   | Server care: app status, disk, dashboard, doctor  | completed         | yes: confirmed by owner, 2026-12-02 (v0.9.0-rc.1–v0.9.0-rc.3, v0.9.0; M10 started)                                                                                              | 24      |
| M10 | 0.10.0  | Updating dermaga, migration guide                 | completed         | yes: confirmed by owner, 2026-12-03 (v0.10.0-rc.1–v0.10.0-rc.6, v0.10.0; M11 started)                                                                                           | 26      |
| M11 | –       | Hardening and release                             | paused            | –                                                                                                                                                                               | 32      |
| M12 | 0.11.0  | Install and access: panel domain, public panel    | completed         | yes: confirmed by owner, 2026-12-15 (v0.11.0; M13 started)                                                                                                                      | 47      |
| M13 | 0.12.0  | UI shell: new information architecture            | completed         | yes: confirmed by owner, 2026-12-15 (v0.12.0; M14 started)                                                                                                                      | 31      |
| M14 | 0.13.0  | Projects (one hidden environment)                 | completed         | yes: confirmed by owner, 2026-12-16 (v0.13.0 on dd261ba; M15 started)                                                                                                           | 23      |
| M15 | 0.14.0  | Image source and volumes                          | completed         | yes: confirmed by owner, 2026-12-17 (v0.14.0 on 6121fb5; M16 started)                                                                                                           | 32      |
| M16 | 0.15.0  | Databases: PostgreSQL                             | completed         | yes: confirmed by owner, 2026-12-18 (v0.15.0 on d14ce17; M17 started)                                                                                                           | 12      |
| M17 | 0.16.0  | umimaclean live                                   | completed         | yes: confirmed by owner, 2026-12-22 (v0.16.0 on 93626de)                                                                                                                        | 46      |
| M18 | 0.17.0  | Databases: MariaDB and Valkey                     | on hold           | on hold by owner decision, 2026-12-22 (not scheduled)                                                                                                                           | 12      |
| –   | 0.17.0  | v1 readiness (backend, live fixes, panel speed)   | completed         | yes: tagged v0.17.0 (owner, 2026-12-25)                                                                                                                                         | –       |
| –   | 0.17.1  | Scheduled database backups                        | completed         | yes: tagged v0.17.1 on 98db0bd (owner, 2026-12-26)                                                                                                                              | –       |
| M19 | 0.18.0  | UI rewrite to the canvas (`dermaga-ui`)           | in progress       | VM proof passed 2026-12-30 on `1152b17`; waiting for the merge and the tag                                                                                                                         | –       |
|     |         | **Total**                                         |                   |                                                                                                                                                                                 | **547** |

Hours are the implementer's estimate for building, testing and writing the evidence of each
milestone; review time is not included. From M16 on, hours are the implementing agent's active working time: M16 was
estimated at 5 h and took about 12 h (owner, 2026-12-18), so M17 and M18 are estimated on that measured scale. The
rows before M16 use the older, much larger scale, so the total mixes both. **Confirmed** is filled only from a written record of the
owner's confirmation; `?` means no such record exists. The owner confirmed M0–M2 and M3a on
2026-11-17; the tags and the start of each next milestone are the supporting records.

Earlier milestones, so their evidence never needs to be opened to start a session:

- M0: completed (spikes, architecture, setup, plan); evidence in `docs/evidence/M0`.
- M1: completed through v0.1.4 (daemon, login, panel shell, brand and dark theme fixes); evidence in
  `docs/evidence/M1`.
- M2: completed through v0.2.1 (generators, reconciliation, ownership markers, empty-database safe
  default); evidence in `docs/evidence/M2`.
- M3a: done (installer and hardening code, unit and fake-host tests, local checks, fixes after the
  review); evidence in `docs/evidence/M3`.
- M12: completed (`v0.11.0`: public panel on its own domain via Traefik + `hook-relay`, `INST-13`/`INST-14`,
  fail2ban `dermaga-panel` jail, GitHub webhook on the panel domain, confirmed by owner 2026-12-15); evidence in
  `docs/evidence/M12`.
- M13: completed (`v0.12.0`: new UI shell, `/server`, `/apps/[id]/*` tabs, self-hosted Geist fonts, Playwright + axe
  light/dark + keyboard walk, confirmed by owner 2026-12-15); evidence in `docs/evidence/M13`.
- M14: completed (`v0.13.0`: Projects with one hidden `production` environment, append-only migration `0008`, `/` project list, `/projects/[id]`, move project under `oha`, zero host change, confirmed by owner 2026-12-16); evidence in `docs/evidence/M14`.
- M15: completed (`v0.14.0`: public images as a source with pinned digests, named volumes, recreate with self-heal, append-only migration `0009`, `0.38 s` measured recreate downtime, confirmed by owner 2026-12-17); evidence in `docs/evidence/M15`.
- M16: completed (`v0.15.0`: managed PostgreSQL 16–19 and custom images such as PostGIS, link variables, Download dump, append-only migration `0010`, DEC-56 and DEC-57, confirmed by owner 2026-12-18); evidence in `docs/evidence/M16`.
- M17: completed (`v0.16.0` on `93626de`: `SEC-15` body limit & relay, internal addresses/aliases, start command, read-only volumes, variable references, resumable uploads with adaptive parts & SHA-256, Download volume, Restore dump, scheduled jobs on systemd user timers with host-side process-group stop on Podman 5.4.2, append-only migrations `0011`–`0013`, full umimaclean panel proof including seed, rollback, throttled upload over Traefik and reboot, confirmed by owner 2026-12-22); evidence in `docs/evidence/M17`.

## Active milestone

**v0.18.0 — UI rewrite to the canvas** (`in progress`, started 2026-12-26; branch `v018-ui`). Source of truth:
`tmp/ui-canvas/` (`canvas.json` + 53 `*.dc.html`, pages 1–8 plus `Database-Backups.dc.html` from page 9; rest of page 9
out of scope). **M18** (MariaDB and Valkey) remains **on hold** by owner decision (2026-12-22, not scheduled).

**Order (updated 2026-12-28 — backend before Part B / step 4 while canvas is reorganised):**
1. **Docs & contract** (`done`): `docs/PLAN.md`, `docs/v018-contract.md`, `docs/PRD/`.
2. **Mock mode & guards** (`done`): `bun run dev:mock`, strict typed handlers, `check-no-mock`, `check-mock-routes`, `smoke.test.ts`.
3. **Part A** (`done` at `f1e2094`): `v0.17.1` Slow 4G baseline, root font-size fix, migration `0005` status mapping + test, `StatusBadge` tones, `NotificationBell` (graceful `404`), shared shadcn components, `/__mock/review`.
4. **Step 5 — Backend (red-first, checkpoints `a→d`)** (`done` at `9a965cb`, checkpoint `d` accepted 2026-12-28):
   - `a`. Pagination (`UI-9`) + new `GET /api/deployments` and `GET /api/domains`.
   - `b`. Project variables (`PRJ-7`–`PRJ-9`), `PUT /api/apps/{id}/env` with `mode`/`version`, audited copy endpoints, release snapshot for rollback.
   - `c`. `.env.example` (`APP-15`) and API side of bulk paste (`APP-16`).
   - `d`. Notifications (`NOTIF-1`–`NOTIF-5`) with full dial-time SSRF protection.
5. **Step 3 Part B & Step 4 — UI redesign**, in three reports:
   - Report 1 (`done`): look, navigation, Home, Projects, sign-in.
   - Report 2 (`done`): full parity for report 1, Add app, all app pages, Deployments, and the
     backend they need (migration `0020`).
   - Report 3 (`done` 2026-12-30, waiting for owner review): Domains, databases, Server, Activity, Settings, Alerts,
     website pictures, and a network per project (`NET-1`–`NET-3`, DEC-66). Migrations `0021` (database settings), `0022`
     (address of a signed-in device), `0023` (project networks) and `0024` (names in the shared network).
6. **Parity, VM proof & release**: assertion-level test diff vs `main`, speed before/after, upgrade `v0.17.1 → v0.18.0` on `dermaga-vm`, CI green → `make release` → annotated tag.
   VM proof `done` 2026-12-30 (`docs/evidence/M19/EVIDENCE.md`). Left for the owner: merge PR #2, tag `v0.18.0`, then update
   `dermaga-vm` with the panel's button before the real server.

- **Rules:** e2e tests keep running against the real Go daemon (never mocks, never weakened); real API wins on any
  mock/API difference; `make check` and `make test-browser` reported at every stop; `ssh dermaga-vm` only (never
  `ssh dermaga`, which is production).
- **Proved on `dermaga-vm` on 2026-12-30** with release builds of `627dc8c` and `1152b17`, except the panel's own Update
  button, which needs the published release:
  - Upgrade from the published `v0.17.1` through the panel, with traffic on every public app; and back.
  - The move to project networks: no container restarts, each project leaves `web`, isolation both ways
    (`test/vm/test_project_networks.sh` and a real connection between two projects), a linked project stays.
    Tried with development builds on 2026-12-29: passed, see `tmp/evidence/v018/ui-3/`.
  - A stop of the app across a reboot: it stays stopped (`RUN-4`). A reboot during the ten-minute look and during the
    move out of `web`.
  - The internal address after a rename, from another container of the project (`APP-17`).
  - The step times of a real build from GitHub (`DEP-10`).
  - A database password change with a connected app (DEC-58).
  - A website picture of an app behind Traefik (DEC-65).
  - The database port on `127.0.0.1` through a real SSH tunnel (DEC-59).
  - Moving an app with a database link: the copy fails, everything goes back; then stop, move, connect and start.
- **Speed** (Slow 4G, first visit without gzip, same machine, `ui/scripts/measure-speed.mjs`, median): report 2 → report 3
  `/` 4.83 s → 4.77 s, an app page 5.17 s → 5.16 s, `/login` 4.55 s → 4.50 s.
- **Handoff (2026-12-26, step 1 docs ready):** verified `tmp/ui-canvas/` has `canvas.json` + 53 `*.dc.html` matching
  all 53 boards across 9 pages. `docs/v018-contract.md` drafted. Waiting for owner approval before step 2.

### Closed: `v0.17.0` and `v0.17.1` (`completed`)

- **v0.17.0 — v1 readiness** (`completed`, tagged `v0.17.0` 2026-12-25): pre-v1 production fixes from the real VPS trial
  (failed-start logs, create without deploying, internal-only create form + validation field reasons, Quadlet volume
  creation on attach, one-off release command, pre-v1 trial fixes, panel compression + immutable caching).
  - **Decision (2026-12-25):** Vite chunk merging is not needed now; 43 requests on `/login` is acceptable after
    `panel-compress` (`gzip`) and `Cache-Control: immutable` (Slow 4G first visit 523.6 KB → 205.6 KB, repeat reload
    522.8 KB → 15.5 KB).
- **v0.17.1 — Scheduled database backups** (`completed`, tagged `v0.17.1` on `98db0bd`, 2026-12-26): S3 backup
  destinations, schedules, retention, restore, `Database-Backups` UI alignment, and Playwright e2e (`backups.test.ts`).

### Closed: M17 (`v0.16.0`) — umimaclean live (`completed`, confirmed by owner 2026-12-22)

- **Requirement IDs:** `NET-1`–`NET-3`, `APP-12`, `APP-13`, `VOL-8`–`VOL-10`, `DB-10`, `JOB-1`–`JOB-7`; changed: `APP-2`,
  `IMG-4`, `DB-5`, `SEC-3`; `SEC-15`, `SEC-16`, `SEC-17`, `SEC-19`.
- **Checkpoints (owner-approved 2026-12-18; M17a splits into M17a1/M17a2 if it does not fit one review sitting):**
  - **Docs**: M16 closed, PLAN hours, M16 `make release` evidence, `rel11_from_v0100.sh` password file, PRD,
    ARCHITECTURE §1 and THREAT-MODEL text for M17.
  - **VM spike** (before code): image sizes of `osrm-backend` and `postgis`, an HTTP health path with a query string,
    `Volume=…:ro,U`, the `web` subnet. Hotspot asked for before any pull.
  - **M17a (~22 h)**: body limit middleware on every daemon route and the relay without its per-connection cap; network
    aliases and name rules; internal-only apps; start command; read-only mounts; variable references; resumable uploads
    (`.tar`, `.tar.gz`, single files) with extraction in `podman unshare`; Download volume; Restore dump with the kept
    pre-restore dump; scheduled jobs on systemd user timers; append-only migration `0011`; routes, tygo types, tests red
    first; `make check` in the CI container. Then stop and report.
  - **M17b (~22 h)**: the M17 screens; `umimaclean.test.ts` (axe light/dark, keyboard); umimaclean from zero on
    `dermaga-vm` through the panel; proofs; `make release RELEASE_TAG=v0.16.0`. Then stop and report.
- **VM proof (M17b):** umimaclean from zero with the real archives (tiles `.tar.gz` 70.9 MB → 76.0 MB, 774 files; OSRM
  `.tar.gz` 74.8 MB → 196.7 MB, 17 files; `osm-import-261101.dump` 5.0 MB plus `osm_schema.sql`, `osm_build.sql`) and a
  1.2 GiB synthetic tar; a dropped connection and a page reload resume the upload; map tiles, OSRM routing, uploads and
  the payments reminder job work end to end; the seed runs as a Manual job with `ADMIN_INITIAL_PASSWORD` and its stored
  output holds no password; data survives redeploy, rollback, restart and one reboot (asked first); recreate timelines
  for web and osrm; Traefik not restarted; `testapp` blue-green with 0 errors under `oha`. Belibayar: sandbox keys if the
  owner provides them in a gitignored file, otherwise empty and listed as not tested.
- **Owner decisions (2026-12-18):** services reach each other on network `web` ("other services on this server", no
  project network); upload parts adapt from 10 MiB down to 1 MiB under Traefik's 60 s read limit, Traefik unchanged;
  Download volume for app volumes only; Restore dump keeps the last pre-restore dump per database on the server (0600,
  counted in the disk check, deleted with the database); health checks stay `http`/`cmd`/`none` (no TCP type); no project
  variables; jobs use the server's time zone read from the server, the UI shows WIB beside it; no failure
  notifications; a **Manual (Run now only)** schedule; SHA-256 per part, staging removed after 24 h, **Restart after
  upload** ticked by default; `.tar` and `.tar.gz` (gzip decompressed while streaming, the unpacked size checked too),
  `.tar.zst` not required; umimaclean's production seed reads `ADMIN_INITIAL_PASSWORD` and prints no password (owner
  changes umimaclean), so no special job type; removing the relay's 25 MiB per-connection cap only together with a body
  limit on every daemon route (small default by middleware, raised only by the upload and restore routes); both releases
  answering a network alias during a blue-green switch is a known limit in ARCHITECTURE.
- **Handoff (2026-12-18, docs and VM spike done):** docs commits prepared (not committed). Spike on `dermaga-vm`
  (build `1e41498`, no pulls, logs `tmp/evidence/M17/logs/m17-spike-*.log`): download sizes from the registry manifests,
  linux/amd64 compressed: `postgis/postgis:18-3.7` 239 MiB, `osrm-backend:v26.11.0-debian` 122 MiB, `node:24.24.0-trixie-slim`
  81 MiB (plus `npm ci` during the umimaclean build); the probe keeps a query string in the health path (200 with
  `/?a=1&b=107.6186,-6.9026`, negative control refused); `Volume=<x>.volume:/data:ro,U` is accepted by Quadlet
  (`-v systemd-<x>:/data:ro,U`), chowns the volume to the container user (1000:1000) and refuses writes, `:U` alone
  writes (negative control); network `web` is `10.89.0.0/24` (gateway `10.89.0.1`, Traefik at `10.89.0.11` now), so
  umimaclean's `TRUSTED_PROXIES` is `10.89.0.0/24`. The test GitHub App's stored repository list on `dermaga-vm` shows
  only `r3p-dev/dermaga-test-app` (M11c's App was created for dermaga-test-app, portfolio and kapturae): the owner adds
  `r3p-dev/umimaclean` to its installation, or confirms after a panel **Sync**. Next: M17a.
- **Handoff (2026-12-22, M17a1 done, not committed; waiting for the owner's review):** M17a is split (owner):
  **M17a1** = body limit and relay, `NET-1`–`NET-3`, `APP-12`, `VOL-8`, `APP-13`, migration `0011`; **M17a2** = `VOL-9`
  uploads, `VOL-10` Download volume, `DB-10` Restore dump, `JOB-1`–`JOB-7` (their tables are added by a later
  append-only migration). The first M17 commit `a926c14` fixed `SQLITE_BUSY` under concurrent writes (CI run
  50230644699). Go checks (gofmt, vet, staticcheck, `go test -race ./...`, firewall test, check-policy) ran in the CI
  container offline with the host module cache; `svelte-check` and prettier ran on the host; the UI dependency
  install, `govulncheck`, `bun audit` and the browser suite did not run (network; see EVIDENCE M17). On `dermaga-vm`
  (no pulls): `Exec=` from the renderer reaches the container literally (`$HOME`, `%`, quotes, backslash), Quadlet
  drops an empty argument (now refused, `APP-12`), `NetworkAlias=` resolves on `web`; migration `0011` on a copy of the
  VM database keeps every row. The SEC-17 name `web` is reserved, so umimaclean's web app needs another name (for
  example `umimaclean`). Next: M17a2.
- **Handoff (2026-12-22, M17a2 done, not committed; waiting for the owner's review):** the owner pushed M17a1
  (`3e2338d..ab46a2b`, CI run 50971199768 green) and asked first for: a red-first e2e of the EnvEditor reference fix (red
  on `1646082`, green on `21c2c54`), proof that the `APP-13` store tests can fail (guard and triggers removed, then
  restored), and a test over every registered route's body limit (`SEC-15`; only the webhook and upload parts are
  above 1 MiB). M17a2: migration `0012` (`uploads`, `db_restores`, `jobs`, `job_runs`); `VOL-9` resumable uploads and
  `dermaga volume-extract` (`os.Root` in `podman unshare`); `VOL-10` Download volume; `DB-10` Restore dump with the kept
  pre-restore dump; `JOB-1`–`JOB-7` on systemd user timers with `dermaga job run`; API and tygo types, no screens yet.
  Found on the development machine (podman 6.2.1): SIGKILL to `podman exec` leaves the command running in the
  container, SIGTERM is passed in, so time limits and Cancel send SIGTERM. Go checks ran offline in the CI container;
  the browser suite and the VM did not run (M17b). The umimaclean web app is named `umimaclean` (owner). Next: M17b.

**M11** (paused 2026-12-13, not reverted; was 1.0.0): Hardening and release (`in progress` until the pause: M11a tagged as `v1.0.0-rc.1` and `v1.0.0-rc.2`; M11b tagged as `v1.0.0-rc.3`; M11c done and tagged as `v1.0.0-rc.4`, Release workflow green — remaining: `REL-1`–`REL-10` VM run from `fresh`, then `v1.0.0`; plan approved by owner 2026-12-03).

- **Requirement IDs:** SEC-1–SEC-23, NFR-1–NFR-8 (self-review), REL-1–REL-11; carried from M10: the Firefox crash,
  `doctor` ACME categorisation, `golang.org/x/mod`, Traefik's restart, `doctor` CLI resolver.
- **Checkpoints (owner-approved 2026-12-03):**
  - **M11a (`v1.0.0-rc.1`)**: step 0 on the VM (panel update rc.6 → `v0.10.0`); `doctor` ACME categorisation and
    CLI resolver, each red first; `golang.org/x/mod` v0.43.0; Traefik restart spike (3 h box, a change ships only at
    0 failed requests); image re-check, `govulncheck`, `bun audit`; SETUP §3.2 fixed.
  - **M11b (`v1.0.0-rc.3`)**: written SEC/NFR self-review with fixes (red first) or reasons; `docs/THREAT-MODEL.md`;
    axe and a keyboard walk on every page; `docs/OPERATIONS.md`.
  - **M11c (`v1.0.0-rc.4`)**: `test/vm` REL harness; REL-1–REL-10 from `fresh` (up to 2 reverts, each asked first; a
    new GitHub App created by the owner on dermaga-test-app, portfolio and kapturae only); REL-11 on the migrated VM
    before the revert (Option A: `v0.10.0 → v1.0.0-rc.4` by installer re-run, with any temporary `traefik.yml` marker
    removal for `v0.10.0` done by a committed test script and recorded in EVIDENCE, plus panel update `rc.4 → v1.0.0`
    after the tag); demo state rebuilt. Then `v1.0.0`: panel update rc.4 → v1.0.0 under `oha`.
- **Resolved finding (2026-12-08, rc.5 VM run):** On `fresh` (`pasta`), `169.254.1.2:80` answers `308` from both `rootless-netns` and `pebble` on the `web` bridge (issuing Pebble cert `9e2c4b10b8fb12` for `hooks.dermaga.test`), whereas `192.168.122.217:80` returns `connection refused` from `pebble` because `192.168.122.217` is local `enp1s0` inside `rootless-netns`. `test/vm/test_dns.sh` now defaults `PEBBLE_GOOD_IP` to `169.254.1.2`.
- **Owner decisions (2026-12-03):** Traefik: spike, ship only at 0 failed requests; release signing: accepted risk
  for 1.0 in the threat model (owner's GitHub account has 2FA), offline ed25519 signing noted for v1.x; Firefox: no
  time-box, the Updates browser tests run on Chromium with the M10 evidence as the reason (M10 FAIL closed as
  "decision recorded"); fresh VM as proposed, the old App and its umimaclean installation untouched, no second
  migration rehearsal unless M11 changes the installer, `migrate bridge` or the cutover; REL-11 from `v0.10.0` by
  installer re-run (Option A, owner-approved 2026-12-05: any temporary `traefik.yml` marker removal for `v0.10.0` via a
  committed test script), panel rc.4 → v1.0.0 after the tag; keyboard
  pass automated, owner check optional.
- **Handoff** (2026-12-03, M11a done; waiting for the owner's review before `v1.0.0-rc.1`):
  - Step 0: panel update rc.6 → `v0.10.0` under load, 3001 × 200 per app, no Traefik restart.
  - Done locally (red first): renewal errors under "certificates", not "traefik file provider"; `doctor` CLI takes
    the resolver from `dermaga.service`; Traefik v3.7.20 (3 advisories); a new Traefik image is pulled before Traefik
    restarts (found while preparing the bump: the restart came first, ~85 s without Traefik); `golang.org/x/mod`
    v0.43.0; CI image digest; `govulncheck` and `bun audit` clean; SETUP §3.2; DEC-50. `make check` green.
  - Spike (DEC-50): 3–5 failed new connections in ~0.1 s after the new Traefik starts; throttle 0 and grace timeouts
    change nothing, so no Traefik change ships.
  - Pre-tag VM check with a working-tree build (dirty): `doctor` CLI `domains dns` OK where v0.10.0 FAILs; under
    load 4801 × 200 per app. **Finding:** the VM's `traefik.yml` has no dermaga marker since `setup_pebble.sh`
    pointed it at Pebble (DEC-44), so dermaga rewrites Traefik's unit but never restarts it: an image bump cannot be
    shown on `dermaga-vm` this way (Traefik switches only at the next reboot). Restored: `v0.10.0`, unit on
    v3.7.19, `dermaga.previous` = rc.6. Answered by the owner: `DERMAGA_ACME_CA` (below).
  - Owner (2026-12-03): first 6 M11a commits pushed, CI green. Answers: test-only `DERMAGA_ACME_CA` drop-in (DEC-44
    extended) with red tests and a VM proof; stay on current versions for 1.0.0; AGENTS.md reboot rule = §3.2 only
    (done); guide clean-up removes unused Traefik images (done). Owner review: finish a failed or interrupted Traefik
    pull (running image compared with the pin) and let `doctor` warn; renewal warning clears after a later renewal;
    ACME resolver errors still shown. All done, red first.
  - VM proof with a build of the tree (`v0.10.0-7-g06af34e-dirty`): guide clean-up removed vps-setup's leftover image
    (the command needed `podman untag` first, fixed in the guide); the tree's `setup_pebble.sh` switched to the drop-in;
    dermaga rendered `traefik.yml` with its marker, pulled v3.7.20 (~11 s) while v3.7.19 served, then restarted
    Traefik; 5981 × 200 per app, 1 of 4028 probe connections failed at the restart (SETUP §6.3 row); `doctor` acme ca
    WARN, traefik owner/image OK; a second `setup_pebble.sh up` restarted nothing.
  - **VM state now:** the tree build runs (dirty), Traefik v3.7.20, test CA through the drop-in, `dermaga.previous` =
    `v0.10.0`. 0.10.0 ignores `DERMAGA_ACME_CA`, so going back to it would render `traefik.yml` for Let's Encrypt:
    REL-11 from 0.10.0 needs this in mind (rc.3 plan). The rc.1 run after the tag: panel update tree build → rc.1
    (no Traefik restart expected), renewal WARN provoked, reboot, seed, denied logins last.
- **Handoff** (2026-12-03, rc.2 local part done; waiting for the owner's review and the `v1.0.0-rc.2` tag):
  - Owner: M11a commits pushed, CI green, `v1.0.0-rc.1` tagged (on 7fc09c5). **Not on GitHub yet** when checked
    (`git ls-remote --tags origin` empty, no Release run): to confirm after the owner pushes the tag.
  - Independent audit (`tmp/audit/audit-dermaga-2026-12-03.md`, not committed). Fixed for rc.2, each red first:
    S1 exact `Origin` (scheme, host, port); S2 login attempts one at a time per client (a parallel one waits) and at
    most two argon2id hashes at once (DEC-51); R9 the first frame after Settings → Health's checks finish showed the
    button at half opacity (`transition` animated `disabled:opacity-50`; `transition-colors` on all 33 such
    controls; the system test now also runs on Chromium); R4 requirement IDs out of HTTP errors and CLI output (a test
    scans every Go string literal); R2 branch names checked like `git check-ref-format --branch`, and
    `--end-of-options` before the ref in `git archive`; R8 the recovery socket refuses passwords under 8 characters.
  - Deferred to M11b (self-review): R1 webhook rate limit can drop the newest push; R3 release-number race in
    `Enqueue`; R5 injectable clock and tests for session limits; R6 audit-log `Total`; R7 disk guard measures the
    mirrors' filesystem and allows builds when `df` fails; R10 `-race` and a Chromium job in CI; the audit's notes
    (Content-Type check, capability allowlist, Containerfile symlinks, missing `master.key` with encrypted data);
    ARCHITECTURE §6.2 runtime states. REL-11 from 0.10.0: decided when planning rc.3 (owner).
  - **Next:** the owner tags rc.2; then one VM run on rc.2 (replaces the rc.1 run): panel update from the tree build
    to rc.2 under `oha` (no Traefik restart expected: same image and static config), S1 and S2 shown live, renewal
    WARN provoked as in M8, reboot per SETUP §3.2, seed, denied logins last; SETUP §6.3 row after it.
  - **1.0.x review (owner, 2026-12-03):** Traefik v3.8, Bun 1.4.5, `modernc.org/sqlite` v1.64.0, svelte 5.60 / kit 3.4 /
    vite 8.4 / typescript 7 and the patch releases in DEPENDENCIES §6; 1.0.0 stays on the current versions.

**M10** (0.10.0): Updating dermaga, migration guide (`completed`, confirmed by owner 2026-12-03; owner tagged `v0.10.0` on `69b4dc3` (rc.6 code plus the rc.6 evidence commit), CI and Release green, release notes = CHANGELOG `[0.10.0]` plus the workflow's Install block; the Firefox browser run: decision recorded in M11, Chromium for the Updates tests).

- **Requirement IDs:** UPD-1–UPD-4, SEC-22 (update side), REL-11, MIG-1–MIG-3.
- **Checkpoints (owner-approved 2026-12-02):**
  - **M10a (~14 h, `v0.10.0-rc.1`, `rc.2`)**: `internal/update` (check only on click, asset for the server's
    architecture, SHA-256 against the release's `checksums.txt`, refuse otherwise); database backup before any
    pending migration in `store.Open` (`VACUUM INTO`, proven to open and pass `integrity_check`, last 3 kept);
    supervised apply in a transient `systemd-run --user` unit (keeps `dermaga.previous`, restarts, health =
    `/api/health` reports the new version and the unit is still active 15 s later, otherwise binary and database
    backup restored and the panel says so); refused while a release, rollback or route change runs and at >= 95 %
    disk; Settings → Updates (ASCII mockups first); `release.yml` puts the version's CHANGELOG section into the
    release notes; installer re-run with the same restore (UPD-4); `dermaga update rollback` (previous binary, and
    the matching database backup when the older binary would refuse the newer schema); test-only
    `DERMAGA_RELEASES_URL` drop-in with a `doctor` warning; time-boxed Traefik graceful-restart spike (results
    only; M10 changes no Traefik static config, unit or image).
  - **M10b (~12 h, `v0.10.0-rc.4`)**: `docs/MIGRATING-FROM-VPS-SETUP.md`, spike first on the `vps-setup`
    snapshot (done 2026-12-03). Order after the spike (DEC-49): install alongside; disable `vps-prune.timer` before
    dermaga keeps any rollback image; copy `acme.json`; `dermaga migrate bridge`; one measured cutover; then each app
    moves into dermaga and its old container goes; remove vps-setup's units and `/etc` files (sudoers last, after
    sudo with a password works); rollback by restoring the moved-aside files. rc.4 fixes the spike's findings 2, 5,
    6, 7 in code and adds `dermaga migrate bridge`; sudoers, the doubled `/etc` files and `vps-prune.timer` are
    guide steps. Rehearsal from a clean `vps-setup` revert with portfolio and Kapturae, downtime per app measured,
    rollback path tested.
- **Owner decisions (2026-12-02):** trust = `checksums.txt` over HTTPS from the same release (signing recorded for
  M11's threat model); a pre-release server is offered pre-releases, a stable one only stable releases; going
  back = automatic restore (UPD-3) plus `dermaga update rollback`, no panel button; database backup before every
  migration with `VACUUM INTO` or the backup API, never a file copy of the open database; load target for
  "update under `oha`" is `dermaga-test-app`, not portfolio; Traefik fix (if any) applied in M11 with the image
  re-check; Kapturae = `r3p-dev/kapturae`; production `USER_NAME` = `server`; portfolio and Kapturae GHCR images
  are public; the test App may be installed on both repos (read only, no pushes); reverting `dermaga-vm` to
  `vps-setup` at the start of M10b approved (demo state may be erased).
- **Owner decisions (2026-12-03, after the M10b spike):** sudo on `dermaga-vm` approved for M10b (installer runs,
  reading root state, removing vps-setup's leftovers, §3.2 reboots); findings 2, 5, 6, 7 fixed in code for rc.4,
  each red test first; the bridge is a Go subcommand (`dermaga migrate bridge`), generic for vps-setup.sh, nothing
  app-specific; the guide disables `vps-prune.timer` in step 3; owner creates the GitHub App on the reverted VM when
  told and installs it read only on dermaga-test-app, portfolio and kapturae; Kapturae's GHCR image: made public by the owner, or build from source (an anonymous pull still got 401 on 2026-12-03, so the rehearsal builds it from the public repo); r3p-dev/umimaclean (owner's thesis app: PostgreSQL + PostGIS, uploads, OSRM) is a test case for
  the v1.1 databases + backups milestone, not for M10.
- **VM proof:** rc.1: upgrade `v0.9.0` → rc.1 by binary replacement (SETUP §6.3) under `oha`; backup only when a
  migration is pending; no request to the release source before the click; through the test source: tampered
  checksum refused, a binary that exits at start restored automatically, a binary that migrates and then crashes
  restored with its database backup; manual rollback rc.1 → `v0.9.0` and forward. rc.2: real panel update rc.1 →
  rc.2 from GitHub under `oha` (0 failed), `dermaga update rollback` rc.2 → rc.1 under `oha` and forward, installer
  of rc.2 over rc.1 and a no-op re-run. Every run: `Traefik restarted: yes|no` with a SETUP §6.3 row, `seed.sh` +
  invariants, reboot via SETUP §3.2, denied logins last.
- **Handoff** (2026-12-03, M10 ready: rc.6 VM run passed; waiting for the owner's `v0.10.0` tag, then confirmation of M10):
  - Owner choices (2026-12-02): Updates tab layout **B** (status and actions left, release notes right, stacked when
    narrow); database backup with `VACUUM INTO`, proven to open and pass `integrity_check`; `dermaga update rollback`
    restores the matching database backup.
  - Done locally: `store` backup before migrations (DEC-47), `internal/update` (release check, SHA-256 download, job,
    manager), `Engine.Busy`, `/api/health`, `/api/updates*`, `dermaga update apply|rollback`, `doctor` release-source
    warning, Settings → Updates, installer `UPD-4`, release notes from CHANGELOG (`make release`, `release.yml`), DEC-48;
    unit/API/installer tests with 11 mutations detected; `make check` green. Evidence: `docs/evidence/M10/EVIDENCE.md`.
  - Open: the Updates browser tests pass in Chromium but crash Firefox's content process (signal 11) in most runs
    (FAIL recorded, cause not found; CI does not run browser tests). `golang.org/x/mod` v0.43.0 exists (kept v0.42.0).
  - Owner (2026-12-02): 8 commits pushed, CI green, tagged `v0.10.0-rc.1` (`1e2a440`; its commit message repeats
    commit 2's subject, content is the docs commit); Firefox: time-box ~1 h, then Chromium for the Updates tests with
    the crash kept as an open FAIL for M11; `golang.org/x/mod` stays v0.42.0 until M11; CHANGELOG date correct.
  - rc.1 VM run done (2026-12-02): Release workflow green and release body = CHANGELOG `[0.10.0-rc.1]`; upgrade
    `v0.9.0` → rc.1 by binary replacement under `oha` (6001 × 200, 0 errors, **no Traefik restart**, no migration);
    `test/vm/release_source.sh` (new): 0 requests before the click, 1 after (control counted); tampered checksum
    refused, binary unchanged, nothing written; a binary that exits at start restored after 79 s and shown in the
    panel; a fixture that migrates (0008) and crashes restored with `dermaga.db.before-v0.10.0-rc.92` (schema 8 → 7);
    manual rollback rc.1 → `v0.9.0` → rc.1 by binary replacement under `oha` (6001 × 200 each, no Traefik restart);
    drop-in removed and `doctor` release source OK; SETUP §3.2 reboot; `seed.sh` + invariants; denied logins last
    (bans 15 → 16).
  - Findings, fixed locally (tests red first) for `v0.10.0-rc.2`: (1) `dermaga update rollback` to 0.9.0 judged it
    "did not start" (0.9.0 has no `/api/health`) and went forward again; (2) the SHA-256 values of a refusal ran out
    of the card. Firefox: same crash with Playwright 1.65.2 and in the official Ubuntu image; Updates tests now on
    Chromium (suite 20/20).
  - Owner (2026-12-02): 5 commits pushed, CI green, tagged `v0.10.0-rc.2` (`83cabc0`); doctor's ACME categorisation is
    an M11 open item; rollback rule: a 404 counts only for a target older than `/api/health`.
  - rc.2: **the release workflow failed** (`TestUpdatesAPI_UPD1_UPD2`, a race between the restarting state and the
    `update_started` audit entry; 145/300 red under `-race -cpu 1,2`, 0/300 after the fix), so no rc.2 release and no
    rc.2 VM run. The rc.2 rollback fix was broader than the owner's rule (any target's 404 counted); fixed with red
    tests (target version from `dermaga version`, cut-off `v0.10.0-rc.1`). Both ship as `v0.10.0-rc.3`.
  - Owner (2026-12-02): 3 commits pushed, CI green, tagged `v0.10.0-rc.3` (`610a8b4`).
  - rc.3 (2026-12-03): Release workflow green, notes = CHANGELOG `[0.10.0-rc.3]`. Race stress (`-race -count=50 -cpu
    1,2,4`): `internal/update` PASS; whole `internal/server` hit Go's 10 min test timeout (total time, the running test
    had run 0 s); its update routes PASS (450 passes, no data race).
  - rc.3 VM run done: panel update rc.1 → rc.3 from GitHub under `oha` (7501 × 200, 0 errors, **no Traefik restart**,
    installed binary = release SHA-256); `dermaga update rollback` rc.3 → rc.1 → rc.3 and rc.3 → `v0.9.0` (rc.1
    finding 1 fixed on the VM), forward from 0.9.0 by binary replacement, all under `oha` with 0 errors and no Traefik
    restart; owner's 404 rule on the VM (0.9.0 code reporting `v0.10.0-rc.93` refused, rc.3 started again); installer
    of rc.3 over rc.1 through the update job (10001 × 200) and a re-run that changed nothing; refusal wraps on the VM
    (overflow 0 px at 1280 and 375); test source removed, `doctor` release source OK; SETUP §3.2 reboot; `seed.sh` +
    invariants; denied logins last (bans 16 → 17). SETUP §6.3 rows added.
  - Open for M11: Firefox content-process crash on the Updates tab; `doctor` files ACME renewal errors under
    "traefik file provider"; `golang.org/x/mod` bump.
  - M10b spike on `vps-setup` (evidence "M10b spike"): installer stops on vps-setup's loaded `inet vps_filter`; foreign
    `web.network` overwritten and foreign Traefik files not reported; vps-setup's `NOPASSWD` sudoers survives the
    installer; cutover with bridge routes for the old containers: 127 ms, certificates reused; rollback tested; apps
    cannot be deployed in dermaga before the cutover (DEC-33 verify). umimaclean (owner's third case) needs a database,
    volumes and a Containerfile: outside v1.
  - rc.4 (local): installer removes the tables the replaced `/etc/nftables.conf` declared; foreign `web.network`
    left alone; startup log and `doctor` ("traefik owner", warn) name foreign Traefik files; the daemon pre-pulls
    dermaga's Traefik image while another Traefik runs; `dermaga migrate bridge` (checked live on `dermaga-vm`:
    headers identical to before the migration). DEC-49, ARCHITECTURE §5.10.
  - Rehearsal part 1 (evidence "Rehearsal, part 1"): portfolio and Kapturae label-deployed from their public GHCR
    images; rc.4 installed alongside in one run (old `inet vps_filter` removed, 8401 × 200 per app, no Traefik
    restart); `web.network` untouched, foreign files logged, `doctor` "traefik owner" WARN, Traefik image pulled
    ahead (85 s, background); first-run and hook domain `hooks.dermaga.test` done.
  - Rehearsal part 2 (evidence "Rehearsal, part 2"): `docs/MIGRATING-FROM-VPS-SETUP.md` followed step by step;
    cutover one Traefik restart (about 0.14 s, 23 of 901 requests per app); portfolio (real domain) and Kapturae
    (temporary domain, own headers, then the domain) moved with 0 failed requests; total rollback and forward again;
    clean-up with sudoers last; reboot; denied logins last. Per-app rollback cost 6 failed requests on rc.4 (container
    stopped before the route went): fixed for rc.5. umimaclean installed in the App but not touched.
  - rc.5 VM run (evidence "rc.5 VM run"): panel update rc.4 → rc.5 under `oha`, 3001 × 200 per app, no Traefik
    restart (SETUP §6.3 row); going back for one app with a plain labelled container plus the bridge: 0 failed. That
    test found an empty `middlewares` section in the bridge file, which Traefik refuses for the whole file provider:
    fixed for rc.6 (red first), checked with a build of the tree. Guide: cutover in a quiet hour (owner).
  - rc.6 VM run (evidence "rc.6 VM run"): release notes = CHANGELOG; panel update rc.5 → rc.6 under `oha`, 3001 × 200
    per app, no Traefik restart (SETUP §6.3 row); bridge for a container without middleware labels has no empty
    section, Traefik serves it, and a portfolio header change loads while the file exists; seed, invariants, denied
    logins last.
  - Next: owner tags `v0.10.0` after CI and confirms M10. M11 open items: Firefox crash
    on the Updates tab, `doctor` ACME categorisation, `golang.org/x/mod` bump, release signing, Traefik's start
    (default certificate for a few handshakes).

**M9** (0.9.0): Server care: app status, disk, dashboard, doctor (`completed`, confirmed by owner 2026-12-02; owner tagged `v0.9.0` on `1fc726d`, CI green).

- **Requirement IDs:** DASH-1–DASH-3, RUN-1–RUN-3, DISK-1–DISK-3, DOC-1–DOC-2, REL-10, NFR-2.
- **Checkpoints (owner-approved 2026-12-01):**
  - **M9a (`v0.9.0-rc.1`)**: runtime status, crash loop (windowed restarts / `start-limit-hit` / repeating `auto-restart`, not cumulative `NRestarts`), brief `podman stats` cache, `RestartApp` (`RUN-1`–`RUN-3`, `DASH-2`), and `push_ignored` Activity throttling (15 min per `(app_id, reason)`, always updating "Last ignored push" with count).
  - **M9b (`v0.9.0-rc.2`)**: **System** menu & page (app version, CPU, RAM available, swap, uptime, pending security updates, reboot-required, 5-category disk breakdown + safe cleanup), Dashboard simple server overview + `DASH-3` warnings (fast local checks + cached network doctor result), `DISK-1`–`DISK-3` (daily + post-deploy cleanup, build log retention, >95% build refusal), `DOC-1`–`DOC-2` in Settings → Health, `NFR-2` & `REL-10`.
- **Handoff** (2026-12-02, M9a VM run passed on `v0.9.0-rc.1`; M9b local part done; waiting for owner review and `v0.9.0-rc.2` tag before the M9b VM run):
  - M9a (`v0.9.0-rc.1`) VM run: upgrade `v0.8.0` → `v0.9.0-rc.1` under `oha` (6001 × 200, 0 errors, **no Traefik restart**), runtime CPU/RAM matched `podman stats` (`0.12%`, `208.9kB / 536.9MB`), cumulative `restart_count=1` stayed `running`, 3 kills in 5 min triggered `crash_loop` with 15 `journalctl` lines and recovered on redeploy (`r3`), `Restart` under `oha` measured brief interruption (`964 × 200, 2 × 502`, `restart` in Activity), `seed.sh` + invariants PASS, denied logins last PASS.
  - M9b local: `doctor.Checker.RunLocal` vs `Run` (Traefik file provider errors, all domains DNS, live GitHub App check), `DISK-1`–`DISK-3` (daily + post-deploy cleanup, build log retention > 20, 5-category breakdown, >=95% build refusal), `/api/system`, `/api/system/cleanup`, `/api/settings/health`, `DASH-3` warnings, `/system` page, `Settings → Health`, `e2e/system.test.ts` (18/18 Playwright tests pass, axe AA, desktop/narrow, light/dark), `make check` green.
  - Next: owner reviews, commits, and tags `v0.9.0-rc.2`; then M9b VM run (including `gosmee` `push_ignored` throttle proof, >95% full-disk trap test, `doctor` failure/restore checks, `NFR-2` RSS, and SETUP §3.2 reboot).
  - **rc.2 & rc.3 VM runs (2026-12-02)**: `v0.9.0-rc.2` verified System page metrics, cleanup preserving live/rollback releases, >95% disk guard, provoked `doctor` failures & restores, `NFR-2` RSS (`18.68 MB` daemon, `42.23 MB` combined), and found Podman 5 `system df` array JSON + `507` disk-full error handling (both fixed in `rc.3`). `v0.9.0-rc.3` verified `rc.2 → rc.3` upgrade under `oha` (6001 × 200, **no Traefik restart**), `/api/system` Podman category (`210063303` bytes), `HTTP 507` at 98% disk with `trap` cleanup, 3 `gosmee` pushes to `test-throttle` → 1 Activity entry + `last_ignored_push.count=3`, `SETUP.md` §3.2 `sudo` reboot (`dermaga`, `traefik`, `testapp` 200), `seed.sh` + invariants, and denied-login check last. `v0.9.0` prepared (`CHANGELOG.md`, `SETUP.md` §6.3, `docs/evidence/M9/EVIDENCE.md`).

**M8** (0.8.0): Domains, HTTPS, headers, middleware (`completed`, confirmed by owner 2026-12-01).

- **Requirement IDs:** APP-2–APP-4, APP-10, APP-11, TLS-1–TLS-5, REL-7, REL-8.
- **Handoff** (2026-12-01, rc.6 VM run passed; `v0.8.0` prepared; waiting for the owner's review and tag, then confirmation of M8):
  - Owner answers (2026-11-27): M8a domains/HTTPS = `v0.8.0-rc.1`, M8b headers/middleware = `rc.2`, then
    `v0.8.0`; DNS gate as planned, no "Request certificate anyway" (possible later option); header model
    "server defaults or own list"; compression and rate limit 100/s burst 200 on by default, also for
    existing apps on upgrade, **only if the spike proves Traefik sees the real client IP through socket
    activation** (otherwise stop and report before enabling rate limit or allowlist anywhere); Pebble with
    real validation + `pebble-challtestsrv` (fallback: Pebble domain blocklist); `DERMAGA_DNS_RESOLVER`
    test-only drop-in with a `doctor` warning; `dermaga-test-app` only (never `portfolio`); REL-8 by
    comparing `curl -sI` against a temporary Traefik with `vps-setup.sh`'s dynamic config on another port
    (without Date/Content-Length); route edits during starting/switching refused with 409; mockups Domains A
    (rows) and Headers & Middleware A (Save per section); the wizard stays single-domain; measure bcrypt
    basic-auth CPU cost under `oha` on the VM and document it (lower cost if heavy).
  - Decisions DEC-38–DEC-44 recorded as proposed, waiting for the owner's approval.
  - Spikes done (2026-11-27, logs `tmp/evidence/M8/logs/spike-*.log`, scripts `tmp/evidence/M8/spike-*.sh`,
    zero residue): Traefik sees the real client IP (live `traefik-https.socket` socket held by `traefik` with
    the workstation as peer; throwaway socket-activated Traefik logs the real host address and allowlist
    200/403); `redirectRegex` permanent = 301 for GET, 308 for POST/HEAD; `noop@internal` works as a verify
    target (418 + token, wrong token 404); Buffering works with the read-only root (spills to the container's
    tmpfs, so it counts against Traefik's 256 MiB), over the limit 413; `customResponseHeaders` responses are
    identical to `stsSeconds`/`contentTypeNosniff`; Pebble with real validation + `pebble-challtestsrv`
    issues 90-day certificates when the A record is `host.containers.internal` (169.254.1.2; the VM's own IP
    is local inside the rootless netns, connection refused) and fails with the reason for no DNS, a dead IP
    and the blocklist; `acme.json` = `le.Certificates[].domain.main` + base64 PEM; Traefik never retries a
    failed order by itself but retries **every** failed domain on **any** dynamic config change; bcrypt
    basic auth costs 3.8 (cost 5) to 19 ms (cost 10) of Traefik CPU per request on the 2-vCPU VM.
  - Owner answers after the spikes (2026-11-27): DEC-38–DEC-44 accepted; DEC-38 extended (a domain without a
    certificate whose order failed leaves the route; back on "Check again" or an hourly retry, the panel shows the
    next try; domains with a certificate stay, a failed renewal is a TLS-4 warning); bcrypt cost 5 with basic-auth
    passwords of at least 12 characters (server-side, hint, Generate button); Max request body capped at 32 MB with
    the reason in the panel.
  - M8a local part done (2026-11-27): migration `0006`, one router per host, `deploy.RouteSpecFor` for switch,
    reconciler and edits, `ApplyRoute` with proof, the domain watcher (DNS gate, failed orders, hourly retry,
    outdated routes), certificate status from `acme.json` and Traefik's log, TLS-4 on the dashboard and in
    `doctor`, `DERMAGA_DNS_RESOLVER`, Domains tab (mockup A), hook domain certificate; unit, golden, fake-host, API
    and browser tests, 12 negative controls; `make check` green. Evidence: `docs/evidence/M8/EVIDENCE.md`.
  - rc.1 VM run done (2026-11-27, owner approved the real-validation Pebble, both `pebble-challtestsrv`
    instances and the `DERMAGA_DNS_RESOLVER` drop-in): new `test/vm/setup_pebble.sh` and `test/vm/test_dns.sh`
    (idempotent), upgrade 0.7.0-rc.5 → 0.8.0-rc.1 under `oha` (6001 × 200, 0 errors, testapp's route rewritten
    per host with proof, no Traefik restart), certificate cases (good → active; wrong → waiting with the record;
    fail → real challenge timeout, out of the route, next try shown; "Check again" brings failed domains back),
    HTTP → HTTPS 301 and www → primary 301, doctor resolver warning and a real 5-minute certificate warned by doctor
    and the dashboard, M8 demo state via `seed.sh` (invariants extended with negative controls), denied logins
    last with the VM-side unban, new `ssh dermaga` after 89 s.
  - Findings: (1) a route change Traefik does not load left the panel without an answer (proof 30 s > HTTP write
    timeout 15 s; route and rows were kept correctly) → fixed locally with a 10 s `RouteTimeout`, needs
    `v0.8.0-rc.2`; (2) a new Pebble forgets Traefik's ACME account (`accountDoesNotExist`) → `setup_pebble.sh`
    resets it; the reason now has plain words; (3) small: "expires in 0 days" wording, `certificate_warnings` null;
    (4) **a Traefik restart cut 51 of ~2000 requests** (46 `tls handshake eof`, 5 `UnknownIssuer`), contrary to
    SETUP §6.3's earlier claim (corrected) → open item for M10 (updates that change Traefik's static config or
    image).
  - Owner (2026-12-01): tagged `v0.8.0-rc.2` (`34988f8`, CI and Release green); M8b becomes `rc.3`; Finding 4
    stays an M10 open item, and **every release whose upgrade restarts Traefik says so in CHANGELOG and in the
    upgrade notes (SETUP §6.3) with the measured impact**.
  - rc.2 VM run done (2026-12-01; the VM had been shut off with the workstation and was started, no revert):
    upgrade rc.1 → rc.2 under `oha` (6001 × 200, 0 errors, no Traefik restart); the Traefik-rejected route edit
    answers in ~10.5 s with Traefik's error, in the API (502) and in the panel's Add domain dialog; the automatic
    hourly retry of `fail.dermaga.test` observed live (back in the route, real challenge timeout, out again,
    next retry +1 h); `setup_pebble.sh down` (no leftovers, idempotent) and rebuild with `seed.sh` (idempotent,
    invariants PASS); denied logins last (bans 5 → 6), new `ssh dermaga` after 71 s.
  - Findings, fixed locally (next tag): wrong plain reason when the server cannot reach the certificate authority
    (said "could not reach this server on port 80"); `setup_pebble.sh down` left `~/.config/dermaga-test`
    (replay ran after `down`).
  - Owner (2026-12-01): committed the rc.2 run; the two fixes ship in `v0.8.0-rc.3` with M8b, no separate tag; go
    for M8b; the rc.3 VM run also verifies both fixes on the VM (CA-unreachable reason with outgoing traffic to
    Pebble blocked briefly, `setup_pebble.sh down` leaves no `~/.config/dermaga-test`, teardown log kept) and states
    whether Traefik restarts.
  - M8b local part done (2026-12-01): migration `0007` (`apps.routing`), `00-global.yml` rendered from the server
    defaults with `default-headers`/`default-rate-limit`/`default-compress` referenced by app routes (DEC-42), chain
    order per DEC-43, `Engine.ApplyDefaults` and `SyncGlobal` proven through a global verify router (DEC-45, spike
    `spike-m8b-noop.log`: an empty `headers` middleware is refused, an empty chain works), headers/middleware/defaults
    API with server-side validation and bcrypt cost 5, Headers & Middleware tab (mockup A) and Settings → Defaults;
    new apps take their limits from the defaults; unit, golden, API and browser tests (axe AA, 1280/375,
    light/dark), 20 negative controls; `make check` green. Evidence: `docs/evidence/M8/EVIDENCE.md`.
  - Owner (2026-12-01): DEC-45 accepted; tagged `v0.8.0-rc.3` (`6bcf9e5`, CI and Release green); asked for the
    full chain on real Traefik and for the reconciler upgrade gap to be closed with a test that is red first, both
    shipping in rc.4 with any VM findings.
  - rc.3 VM run done (2026-12-01): upgrade rc.2 → rc.3 under `oha` (6001 × 200, 0 errors, **no Traefik restart**);
    REL-8 identical to a temporary Traefik configured like `vps-setup.sh` (with and without gzip); header change in
    `curl -sI` right after the save; a defaults change skips testapp while it has its own headers and reaches it
    without a new route file once it uses the defaults; full chain on real Traefik (allowlist 403 incl. the VM's
    own loopback, rate limit 429, basic auth 401/200 at cost 5, 413 over 1 MB, compression in the chain); refused
    headers/middleware/defaults changes restored with Traefik's error; CA-unreachable reason right when Traefik has
    no ACME client yet; teardown leaves no `~/.config/dermaga-test` (log kept: `vm-teardown-rebuild-rc3.log`);
    demo state (own headers with `X-Demo-Header`, user `demo`); denied logins last (bans 6 → 7), `ssh dermaga` 72 s
    later.
  - Findings, fixed locally for rc.4 (tests red first): (1) the rc.3 CA-unreachable fix missed Traefik's wording
    once it already has an ACME client (order fails with "unable to communicate with the API server"); (2) a 413
    from the body limit is logged as an error and could become the reason shown for a refused change; (3) the
    reconciler upgrade gap (owner request): routes it writes now carry the built-in value for any `default-*`
    name the current `00-global.yml` lacks. Invariants check default references too.
  - Not run: real gzip on testapp (its responses are 10 bytes, below Traefik's 1 KB threshold); needs a larger
    file in `r3p-dev/dermaga-test-app` (owner push).
  - Owner (2026-12-01): committed and tagged `v0.8.0-rc.4` (`953d4e0`, CI and Release green); pushed `big.txt`
    (4 KB) to `r3p-dev/dermaga-test-app` (`fba0883`).
  - rc.4 VM run done (2026-12-01): upgrade rc.3 → rc.4 under `oha` with basic auth (6001 × 200, 0 errors, **no
    Traefik restart**, route files byte-identical); CA-unreachable reason right with Traefik's ACME client stored
    (order failed, no restart); real gzip on `/big.txt` after redeploying testapp r2 under `oha` (895 × 200):
    52 bytes on the wire, 4096 after gunzip, none without `Accept-Encoding`, `/` (10 bytes) not compressed; demo
    state and invariants PASS; denied logins last (bans 7 → 9, `recidive` too), `ssh dermaga` 122 s later.
  - Finding (not fixed, owner decision): "Check again" pressed while the domain watcher was applying a route got
    409 "A release of this app is starting or switching traffic", though no release ran (the watcher holds the
    same app lock for its ~1 s route proof); the state was saved and the next tick applied it.
  - Owner (2026-12-01): fix finding 13 before 0.8.0 as rc.5 (lock holder recorded, bounded wait for the
    watcher's proof, 409 naming the running change), reproduced first with a red test, plus a negative control.
  - rc.5 local (2026-12-01): `tryLockApp`/`lockAppWait`/`lockAppForPanel`/`unlockApp` with `Lock*` kinds and
    `AppBusyError` (DEC-46); `TestPanelChangeWaitsForWatcherProof` (Save and Check again during a held watcher
    proof) red before the fix with the VM's exact wording, green after; `TestBusyNamesTheRunningChange`; 6
    mutations detected; `-race` clean; budget test now counts the 2 s wait.
  - Owner (2026-12-01): tagged `v0.8.0-rc.5` (`f1ff81a`, CI and Release green); asked for the rc.5 VM run and
    then the `v0.8.0` preparation.
  - rc.5 VM run done (2026-12-01): upgrade rc.4 → rc.5 under `oha` (6001 × 200, 0 errors, **no Traefik
    restart**); deliberate repro caught the watcher's proof both times (Check again and Save sent while its
    verify token was in the route file), but **both got 409 after 2.0 s** with the watcher's wording: the
    watcher's proof took 2.1 s, longer than the 2 s wait (FAIL against the expected 200); stalled variant 409
    after 2.03 s with the watcher's wording (PASS); `01-hook-domain.yml` restored exactly, testapp 200, hook
    endpoint 401 for an unsigned POST as before (200 needs a signed delivery), invariants PASS once the
    watcher's next proof had finished (a first check ran mid-proof: script bug, fixed); denied logins last
    (bans 9 → 10), `ssh dermaga` 74 s later.
  - Cause: Traefik applies file changes at most every 2 s (`providersThrottleDuration`, default 2 in the pinned
    image) and the probe asks every second, so a proof takes 2–3 s, not "under a second" as DEC-46 assumed.
  - rc.6 local: `PanelLockWait` 4 s, `DefaultRouteTimeout` 8 s (4 + 8 + 2 s margin < 15 s write timeout);
    `TestPanelChangeWaitsForWatcherProof` gains 2.5 s proofs (red with 2 s, green with 4 s); 4 more mutations
    detected; `-race` clean. `v0.8.0` not prepared: a release candidate failed its VM check.
  - Owner (2026-12-01): 401 before and after the stall is enough for the hook domain (signed delivery proven in
    M7); route proof limit 8 s approved; tagged `v0.8.0-rc.6` (`79dc09a`, CI and Release green).
  - rc.6 VM run done (2026-12-01): upgrade rc.5 → rc.6 under `oha` (6001 × 200, 0 errors, **no Traefik
    restart**); Check again and Save sent during the watcher's proof both answered **200 after 4.2 s** (the
    watcher's token left after 2.1 s, the panel's own proof followed at once); stalled variant 409 after 4.03 s
    with the watcher's wording; `01-hook-domain.yml` restored exactly, testapp 200, hook endpoint 401 as before,
    invariants PASS; denied logins last (bans 10 → 11), `ssh dermaga` 102 s later.
  - `v0.8.0` prepared: CHANGELOG `[0.8.0] - 2026-12-01` (upgrade note: no Traefik restart, no static config,
    unit or image change since `v0.7.0`), SETUP upgrade notes complete.
  - Next: owner reviews, commits and tags `v0.8.0`; confirms M8 (status row then `completed`); then M9 plan.

**M7** (0.7.0): Zero downtime: push-to-deploy, redeploy, rollback (`completed`, confirmed by owner 2026-11-27).

- **Requirement IDs:** DEP-1, DEP-2, DEP-4, DEP-10, APP-8, REL-6.
- **Handoff** (2026-11-27, M7 completed: owner tagged `v0.7.0` (`4b37ae2`, CI and Release green) and confirmed M7; the gosmee forwarder now lives in `test/vm/gosmee-forward.sh`; next session: M8 plan first):
  - Done: rc.5 VM run (scratch swept on start, app removed twice with 0 leftovers, demo state restored); CHANGELOG `[0.7.0]`; owner cleanup of the smee run done.
  - Next: owner tags `v0.7.0` and confirms M7; then M8 (domains, HTTPS, headers, middleware).
- **rc.4 handoff** (2026-11-27, M7b VM run on `v0.7.0-rc.4` done):
  - Done: real pushes via smee/gosmee `--exec` (byte-exact proven, 1-byte negative control 401), push → live and failing health under `oha` 50 req/s (0 non-2xx, 0 errors each), other branch and unmatched watch path ignored, GitHub Redeliver deduped, app removed, demo state restored (testapp r1, watch paths `Containerfile`), denied logins last, new `ssh dermaga`; `make test-browser` on 7070.
  - Finding: removal left `builds/<app>` and crash-left `.dryrun-*` folders; fixed locally (RemoveApp + sweep on Start) with tests; needs `v0.7.0-rc.5` and a short VM proof (sweep on start, remove + recreate with 0 leftovers) before the final `v0.7.0`.
  - Owner cleanup: delete the `dev` branch, set the App's webhook URL back to `https://hooks.dermaga.test/hooks/github-app`.
- **Earlier handoff** (2026-11-27, M7b local part done; waiting for the owner's commits and the `v0.7.0-rc.4` tag before the VM run):
  - Done (M7b local): `webhook.Push` → `deploy.Engine.HandlePush` (branch, deleted ref, auto-deploy, watch paths, same-commit dedupe, DEP-5 queue), ignored pushes in Activity and under "Last ignored push" in Settings → GitHub, `auto_deploy`/`watch_paths` on `PATCH /api/apps/{id}` with server-side validation, Deploy on push section in the Settings form (owner choice A), 3 s polling while the tab is visible, rollback dialog push notice; unit, webhook, API and browser tests with negative controls; `make check` green. No migration. DEC-37.
  - Owner answers (2026-11-27): DEP-5 as is; ignored pushes in Activity + Settings → GitHub; auto-deploy stays on after rollback, with the dialog notice; dedupe same SHA queued/running/live; polling 3 s; Settings layout A; gosmee `--exec` + `curl --resolve --cacert`, stop and ask if the body is not byte-exact; release as `v0.7.0-rc.4`.
  - Next: owner commits and tags `v0.7.0-rc.4`; then the VM run: a new smee channel and the App's webhook URL (owner steps, exact commands given then), gosmee `--exec` forwarder verified byte-exact, real pushes via `r3p-dev/dermaga-test-app` (main → live with `oha` 50 req/s, failing health with `oha`, another branch ignored, unmatched watch path ignored), 0 leftovers after removing the app, denied logins last.
- **Previous handoff** (2026-11-27, M7a done on `v0.7.0-rc.3`):
  - Done: M7a code; rc.1 finding (`sniStrict`) fixed in rc.2; rc.2 VM run; rc.3 fixes for the rc.2 findings
    (recovery cleanup shared with the engine, stray env files and interrupted images swept, log saved during
    the release, 10 s drain on recovery, DEC-36 short values not masked). rc.3 VM run: binary upgrade, `kill -9`
    mid-switch (drain 10.3 s, env file gone, log up to the crash), rollback 6.8 s, oha 0 non-2xx/0 errors,
    invariants, denied logins last, new `ssh dermaga`. Evidence: `docs/evidence/M7/EVIDENCE.md`.
  - Owner preference: tag commands are annotated (`git tag -a vX -m "..."`).
  - Next: owner's go; then M7b (push-to-deploy, APP-8 watch paths, live status, gosmee journey).
  - Owner choices (2026-11-26, later): Deployments tab = rows layout (mockup A); rollback dialog = compact
    (mockup A, no typed confirmation); apps run with Quadlet `RunInit=true` (verified by dry-run on Debian 13
    before use); `m3_check.sh` unbans via VM-side `systemd-run` timers and proves the ban from fail2ban's log.
  - Owner decisions (2026-11-26): the M7a/M7b split below; refuse a deploy when `MemAvailable` < the
    candidate's memory limit (shown in the deploy dialog when checkable up front); refuse rollback while
    the same app is building ("Cancel the running build first"); labels `inactive` → "Previous release",
    `rolled_back` → "Rolled back", `switching` → "Switching traffic"; rollback uses the release-time env
    through immutable encrypted env versions; the owner does every push to `r3p-dev/dermaga-test-app`
    (fish commands given when needed); all M7 tests use `dermaga-test-app`, never `portfolio`; watch paths
    are one `path.Match` glob per line, a trailing `/` means the whole folder, validated server-side;
    requirement codes stay in CLI output and raw HTTP error bodies, and are mapped to plain wording if the
    panel ever shows one; ASCII mockups before the Deployments tab and rollback dialog are built.

**Every milestone** also meets the general acceptance criteria of `AGENTS.md` "Milestone loop": tests for its
criteria (unit, golden, fake-host, fake-GitHub, API with authentication and the PRD rule, browser tests
for the main journeys, named by requirement ID), `make check` passes without deprecation warnings, the
VM checks run on `dermaga-vm` with a binary from the commit under review, the demo state updated,
`docs/ARCHITECTURE.md`, `docs/DEPENDENCIES.md`, `docs/SETUP.md` and `CHANGELOG.md` current,
`docs/evidence/M{N}/EVIDENCE.md` with excerpts and screenshot descriptions (desktop and narrow); the raw
logs and screenshots stay in `tmp/evidence/M{N}/` (DEC-26).
**Every feature ships in the panel** (`UI-1`).

Until the installer exists (M3), development runs on the VM's `vps-setup` snapshot, with the daemon,
Traefik config and units installed the way `docs/SETUP.md` describes.

## M0: Spikes and plan

No application code. Throwaway spike code lives in `spikes/` and is deleted in M1. Stop and report
after this.

1. Read `docs/PRD/` and `docs/ARCHITECTURE.md` §1, and list anything unclear, contradictory or
   missing.
2. **GitHub App spike first** (it decides whether the panel can stay private): the manifest flow with
   `redirect_url` and `setup_url` on `http://localhost:7070`, the code conversion, the installation
   redirect, one repo-scoped installation token, a clone with the token passed through environment git
   config, and how push deliveries can reach the VM behind NAT. Record what happens when the App is
   created before the hook domain is set; decision: the hook domain must be set before the manifest
   flow can be initiated, though its DNS does not need to be verified yet (ensuring the App is created
   with its real webhook URL from the start without blocking setup on DNS propagation; deliveries begin
   arriving once DNS and certificates are in place). I do the GitHub clicks. If localhost redirects
   don't work, stop and report options before anything else.
3. Spikes on `dermaga-vm`, each with raw output:
   1. Traefik (rootless, pasta, network `web`) reaching a Unix socket through a relay container on
      `web`, with the socket's directory mounted so a daemon restart doesn't break it; no new host
      port; containers cannot reach host loopback.
   2. An HTTP probe into a container on `web` from the rootless netns, resolving names via
      aardvark-dns.
   3. Traefik file-provider reload with atomic rename in a mounted directory: latency, JSON in `.yml`,
      the "one invalid file freezes updates" behavior, and a token router on an internal entry point
      to verify a switch.
   4. Traefik ACME with socket-activated :80/:443: which challenge works, where certificates are
      stored, and how dermaga can read certificate status without exposing Traefik's API (Pebble).
   5. Quadlet: `Notify=healthy` behavior and stop handling, dry-run validation, which limit keys
      Debian 13's Podman accepts, `DefaultDependencies=false` at boot, restart with backoff.
   6. `podman build` with build-time variables: measure what `--build-arg` leaves in `podman history` /
      `podman image inspect` (with and without use in `RUN`), confirm values never appear in dermaga's
      build logs (SEC-9 masking still applies to logs), and estimate the cost of supporting `--secret` +
      `RUN --mount=type=secret`.
   7. A binary with `modernc.org/sqlite` and an embedded SvelteKit build: size and idle RSS.
   8. SSH local forwarding to `127.0.0.1:7070` with `vps-setup.sh`'s sshd config; stream-local
      forwarding refused.
4. Check the current docs of Podman/Quadlet, Traefik v3 (including ACME), the GitHub App manifest flow
   and installation tokens, SvelteKit/Svelte 5 and Tailwind v4. Note anything that affects the design,
   and confirm each tool is maintained.
5. Write `docs/ARCHITECTURE.md` §2–§7 (including the state machines as tables) and `docs/SETUP.md`
   (dev machine, the test VM and its snapshots, the test GitHub App, teardown, and real GitHub webhook
   deliveries to the VM via smee.io / `gosmee` with dev webhook URL overridden by a dev-only flag/env
   not present in the UI or release builds; signed-payload replay remains the method for automated
   tests). Complete this plan (acceptance criteria and hours per milestone). List any decision in
   `docs/ARCHITECTURE.md` §1 you believe must change, and why.

## M1 (0.1.0): Foundation: daemon, login, panel shell

Repository skeleton (Go module, `Makefile`, CI, `LICENSE` Apache-2.0 with the copyright line I give
you, `README.md`), the daemon, login and sessions, the recovery commands, the panel shell.

Acceptance criteria:

- `make check` passes locally and in CI (Debian 13 container, actions pinned by SHA); binaries for both
  architectures; the panel shows the version from the tag.
- SEC-1 (refuses root), SEC-3 (foreign Host 421, missing/foreign Origin 403), SEC-7, SEC-15, ADM-1–3,
  ADM-6, SRV-1–2 (recovery commands; `dermaga panel` prints the SSH block), AUD-1–2; migrations (fresh,
  re-run, newer DB refused); secrets (round-trip, tamper, wrong key).
- Panel: login, layout and navigation, a dashboard showing real daemon status, the audit log page.
- On the VM: the daemon runs as a user service; login through `ssh -L` from the laptop works and shows
  in the audit log; idle RSS and binary size re-measured with the real embedded SvelteKit production
  build (NFR-2; M0 Spike 3.7 measured an estimated ~12 MB binary and ~18.8 MB RSS using simulated assets).
- `spikes/` deleted; relay and probe ported into the project.

## M2 (0.2.0): Generators and reconciliation

Typed structs → Quadlet units, Traefik static/global/app files (full middleware model, ACME resolver,
verify router); dry-run validation; startup reconciliation.

Acceptance criteria:

- Golden tests for every generator (minimal app, every middleware toggle, aliases + www, path prefix,
  basic auth, allowlist, body size, custom/removed headers, ACME on every router, verify router only in
  the switch rendering).
- SEC-16–SEC-19: injection tests on every user-controlled field; units pass the dry run on the VM.
- DEP-10: reconciliation tests with a fake host (orphan removed, missing file re-rendered, stopped live
  unit started, leftover verify router removed, foreign files untouched).
- Default headers equal `vps-setup.sh`'s (REL-8, generator side).

## M3 (0.3.0): Installer, hardening, lockout guard

Acceptance criteria:

- INST-1–INST-12 (INST-10 removed from v1.0.0, owner decision DEC-23), HOST-1–HOST-7, LOCK-1–LOCK-5,
  LAP-1–LAP-2, SEC-22 (installer side).
- VM from `fresh`, each run separately (needs a `v0.3.0-rc.2` pre-release tag from me; `v0.3.0-rc`
  stays without a release): (a) provider key present → only Enter at every choice, plus typing the
  sudo password when passwd asks for it; (b) no key → guided paste; (c) wrong key → confirmation can't complete,
  old access works, re-run succeeds; (d) confirmation window closed → old access works; (e) a port scan
  during the whole install never shows 7070; (f) laptop command pasted twice in bash and in fish → one
  block; (g) re-run is a no-op; (h) reboot → the daemon and Traefik are back.

Open items / decisions for M3:

- **LAP-1 laptop command identity matching**: The `LAP-1` laptop command should get the login public key's
  fingerprint embedded by the installer, look for a matching `~/.ssh/*.pub` on the laptop, and write
  `IdentityFile` (with `IdentitiesOnly yes`) only for a real match; with no match it writes no `IdentityFile`
  and tells the user. The logic runs inside `sh -c '...'` so it pastes in bash, zsh and fish.
  (Does not conflict with PRD `LAP-1`; refines the exact `Host dermaga` block content to prevent multi-key SSH failures).
  Implemented in M3a: `internal/access`, DEC-21.

Checkpoints: **M3a** installer and hardening code with unit and fake-host tests, local checks only;
**M3b** scenarios a–h on `dermaga-vm` from `fresh` with the `v0.3.0-rc.2` pre-release.

**Between M3 and M4** (owner decision DEC-25): one separate change upgrades `prettier-plugin-svelte`
to 4.x, Go to 1.27 and Bun to 1.4.4, each version and checksum taken from a logged query.

## M4 (0.4.0): First-run setup and panel access

Acceptance criteria:

- SETUP-1–SETUP-3, LAP-3, ADM-4–ADM-5, SEC-8, SEC-10, TLS-5 (hook domain certificate, Pebble).
- From a fresh install: `ssh dermaga` + browser → `/setup` → panel, without any command typed on the
  server; token reuse, expiry and use after setup refused; a password change ends other sessions; TOTP
  changes require re-auth.
- INST-12 completed (owner decision DEC-23): once SETUP-1 exists, the installer prints the first-run
  link; the `dermaga admin set-password` hint from M3 becomes the fallback only.
- ACME without an e-mail (DEC-20, owner agreed): with Pebble, check how Traefik registers and reuses
  its ACME account when `email` is empty, and record the result.
- Carried over from M1 (owner decision, 2026-11-17): the audit log table becomes stacked rows on
  narrow screens, per `docs/CONVENTIONS.md` §5.2, with a narrow-width screenshot.

Checkpoints: **M4a (~10 h)** first-run setup (SETUP-1, SEC-8, SETUP-2 password + TOTP steps with
persistent warning and `doctor` check, SETUP-3 `dermaga panel`, INST-12 first-run link, login TOTP);
**M4b (~10 h)** hook-domain step with DNS check, TLS-5 and ACME without e-mail with Pebble (DEC-20),
LAP-3, ADM-4, ADM-5, SEC-10, and narrow-screen stacked audit-log rows.

## M5 (0.5.0): Connect GitHub

Creating the GitHub App from the panel, installing it, listing repositories, the server-wide webhook
endpoint, disconnecting.

Acceptance criteria:

- GHA-1–GHA-8, SEC-9, SEC-11–SEC-14.
- With a real GitHub account (I click): App created from the panel, installed on a test repo, the repo
  visible in the panel; removing the repo on GitHub is reflected.
- Webhook tests: bad signature 401 before parsing, > 25 MiB 413, unknown repo 202 ignored, duplicate
  delivery deduped, rate limit; a real delivery reaches the daemon and shows as "last delivery" in the
  panel.
- The App's key and tokens never appear in `ps`, logs, files or the database in plaintext (greps
  shown).

Checkpoints: **M5a (~14 h)** App connect + repositories (`GHA-1`–`GHA-6`, `SEC-9`, `DEC-09`, `0003` migration, Settings → GitHub UI, fake-GitHub & Playwright tests); **M5b (~14 h)** webhooks + `hook-relay` Quadlet (`Rootfs=` empty-dir spike on `dermaga-vm`, `01-hook-domain.yml` wiring, `hooks.sock` handler, `GHA-7`, `GHA-8`, `SEC-11`–`SEC-14`, real GitHub + smee/replay VM verification, `0.5.0` bump).

## M6 (0.6.0): First deploy: wizard, build, env, logs

The wizard, mirrors and exports, builds with limits, build-time and runtime env, the first deploy (no
switch yet: one release), build and runtime logs, cancel.

Acceptance criteria:

- WIZ-1–WIZ-6, APP-1, APP-5–APP-7, APP-9, DEP-3, DEP-5–DEP-9, LOG-1–LOG-2, UI-1–UI-7.
- Portfolio created through the wizard and live (Pebble certificate); a build-time
  variable reaches the build and doesn't appear in build logs; a runtime variable reaches
  the container.
- A failing first deploy leaves nothing; a running build cancelled from the panel leaves nothing; a
  repo without a Containerfile shows the guidance.

## M7 (0.7.0): Zero downtime: push-to-deploy, redeploy, rollback

Acceptance criteria:

- DEP-1, DEP-2, DEP-4, DEP-10, APP-8, REL-6.
- `git push` to the test repo → live; push to another branch ignored; watch paths respected.
- `oha -w` at 50 req/s against `r3p-dev/dermaga-test-app` (owner decision: never `portfolio`, which has
  production CD) during (a) a successful redeploy and (b) a deploy whose health check fails: **0 non-2xx,
  0 connection errors**, raw output.
- Rollback < 10 s with zero downtime; daemon killed mid-switch → one live release and no verify router
  after restart; the state machine covered with a fake host.

Checkpoints (owner-approved 2026-11-26), each reaching the panel:

- **M7a (~18 h, `v0.7.0-rc.1`)**: blue-green redeploy and rollback end to end (`DEP-1`, `DEP-2`, `DEP-4`,
  `DEP-9`, `DEP-10`): verify-router switch proof, drain and stop, failure at every step keeps the old
  release, restart recovery, memory pre-check, image retention (live + 5), immutable encrypted env versions
  (migration `0005` with a `0004` upgrade test), Deployments tab with Redeploy and Rollback; VM: `oha` during
  redeploy, failing health, rollback, daemon killed mid-switch.
- **M7b (~14 h, `v0.7.0-rc.4`; rc.2 and rc.3 went to M7a fixes)**: push-to-deploy (`APP-8`, `DEP-5`, `UI-7`, `REL-6`): branch and watch-path
  filters, dedupe by delivery and commit, auto-deploy toggle, live deployment status; VM: real pushes via
  smee/gosmee with `oha`, 0 leftovers after removal.

**Step 0 before M7 (`v0.6.2`)**: full-width content, a server overview with API values only, no requirement
codes in visible text, no tagline footer.

## M8 (0.8.0): Domains, HTTPS, headers, middleware

Acceptance criteria:

- APP-2–APP-4, APP-10, APP-11, TLS-1–TLS-4, REL-7, REL-8.
- Every control exercised in the browser; a header change shows in `curl -sI` within seconds;
  portfolio's headers match `vps-setup.sh`'s, compression on; a route edit Traefik can't load restores
  the old file and DB row and shows the error; global defaults affect only apps without overrides.
- Certificate status shown for a domain with correct DNS (Pebble certificate active), wrong DNS
  (waiting, with the record to create) and a failed challenge (reason shown).
- Owner decision (2026-11-27): `dermaga-test-app` replaces `portfolio` in every M8 check.

Spikes first (`dermaga-vm`, throwaway Traefik and Pebble on non-colliding ports, transient units, temp
directories, zero residue), each with a negative control: Traefik sees the real client IP through socket
activation (gate for rate limit and allowlist); `redirectRegex` permanent status code; ACME retry after a
failed order and on later config changes; Traefik's ACME error log line; `acme.json` layout; `noop@internal`
as a verify target in a file; Buffering with a read-only Traefik root; header rendering as
`customResponseHeaders` equals the current `stsSeconds`/`contentTypeNosniff` output; Pebble real validation
with `pebble-challtestsrv` reaching the VM's HTTP port (fallback: domain blocklist); Pebble certificate
lifetime; bcrypt basic-auth CPU cost under `oha`.

Checkpoints (owner-approved 2026-11-27):

- **M8a (~15 h, `v0.8.0-rc.1`)**: domains and HTTPS (`APP-2`, `APP-10` for domains, `TLS-1`–`TLS-5`,
  `REL-7`): one route builder for switch, reconciler and edits (DEC-40); one router per host (DEC-39); DNS
  gate with a 5-minute recheck and "Check again" (DEC-38); certificate status from `acme.json` and
  Traefik's log, also for the hook domain; TLS-4 warning on the dashboard and in `doctor` (DEC-41);
  migration `0006` (append-only) with a `0005` upgrade test; Domains tab (mockup A). VM: correct DNS →
  active, wrong DNS → waiting with the record, failed challenge → reason; HTTP → HTTPS and 301 redirects;
  upgrade from `v0.7.0` keeps testapp serving.
- **M8b (~15 h, `v0.8.0-rc.3`; rc.2 went to M8a fixes)**: headers and middleware (`APP-3`, `APP-4`, `APP-10`, `APP-11`, `REL-8`):
  header model and global defaults in `00-global.yml` (DEC-42), middleware with defaults (DEC-43), Headers &
  Middleware tab (mockup A, Save per section), Settings → Defaults. VM: `curl -sI` change within seconds,
  REL-8 comparison, a route Traefik cannot load restored with the error, global defaults only on apps
  without overrides, bcrypt cost measured; demo state with a domain, a www redirect, a custom header and
  basic auth.

## M9 (0.9.0): Server care: app status, disk, dashboard, doctor

Acceptance criteria:

- DASH-1–DASH-3, RUN-1–RUN-3, DISK-1–DISK-3, DOC-1–DOC-2, REL-10, NFR-2.
- A crashing app shows as crash loop with its last log lines and recovers after a fixed redeploy;
  Restart works; current CPU/RAM match `podman stats`.
- Cleanup keeps the live and rollback images and removes the rest (disk usage before/after shown); a
  disk filled above 95 % on the VM refuses new builds while apps keep serving.
- Each `doctor` failure shown when provoked; daemon idle RSS < 30 MB and Traefik + daemon < 100 MB
  after a fresh restart; everything back after a reboot.

Note (owner, 2026-11-26): M9 also adds a **System** page (app version, CPU, RAM, disk). The v0.6.2 Dashboard
shows only the values the API already returns; detailed host metrics belong on that page.

## M10 (0.10.0): Updating dermaga, migration guide

Acceptance criteria:

- UPD-1–UPD-4, SEC-22 (update side), REL-11, MIG-1–MIG-3.
- Update from the previous pre-release to a new one in the panel while `oha` runs against portfolio:
  zero failed requests; a tampered checksum refused; a new version that fails to start is rolled back
  automatically.
- `docs/MIGRATING-FROM-VPS-SETUP.md` rehearsed on the `vps-setup` snapshot with portfolio and Kapturae
  (ask me for Kapturae's repo), downtime measured, rollback path tested.

## M11 (1.0.0): Hardening and release

Acceptance criteria:

- A written self-review of `docs/ARCHITECTURE.md` §1.2 (SEC-1–SEC-23) and NFR-1–NFR-8, each finding
  fixed or recorded with a reason; `docs/THREAT-MODEL.md`.
- Every release criterion REL-1–REL-11 demonstrated with evidence on a fresh VM; `test/vm/` harness
  complete; accessibility check of every page (automated plus a keyboard pass).
- `govulncheck` and `bun audit` reviewed with each finding explained; image versions re-checked.
- `docs/OPERATIONS.md` (everyday operation, recovery commands, updating) and `CHANGELOG.md` complete;
  version 1.0.0.

**After the tag**: I migrate the production VPS by following the guide (you never connect to it).

## M12 (0.11.0): Install and access

See the Active milestone for checkpoints and requirement IDs. Acceptance: a fresh install asks for the panel
domain and one password and ends with the panel on `https://<panel domain>` (Pebble on `dermaga-vm`); wrong DNS
stops the installer before any change; `panel.sock` answers nothing before an admin password exists; spoofed
`X-Forwarded-For`/`X-Real-Ip` change nothing; 10 failed logins ban the client on 80/443 only; a signed push to
the panel domain deploys; the port scan shows only SSH, 80 and 443; an rc.6 server moves its webhook from the
hook domain to the panel domain with every app serving.

## M13 (0.12.0): UI shell

2–3 static HTML mockups of the project page and the service page in `tmp/dokploy/mockups/` (desktop and narrow,
dark and light); the owner picks; then the new information architecture on the existing features only.

## M14 (0.13.0): Projects

Projects with one hidden "production" environment each (append-only migration); existing apps and fresh
installs in "Default"; app names stay globally unique; no host change (golden files unchanged).

## M15 (0.14.0): Image source and volumes

A public image as a source; named volumes; apps with volumes deploy with recreate and show the expected downtime
before the deploy. PRD and ARCHITECTURE §1 (`SEC-19`) wording for volumes is written when this starts.

## M16 (0.15.0): Databases: PostgreSQL

Managed PostgreSQL 16–19, or a compatible custom image (PostGIS, pgvector); link to an app (generated
`DATABASE_URL` and friends); "Download dump" (`docs/PRD/apps.md` §9). Details under Active milestone.

## M17 (0.16.0): umimaclean live

The app, PostgreSQL with PostGIS and OSRM on `dermaga-vm`, set up through the panel only; data through redeploy,
rollback, restart and reboot. New: network aliases, internal-only apps, start command, read-only mounts, variable
references, resumable uploads into volumes, Download volume, Restore dump, scheduled jobs. Details under Active
milestone. Its GitHub App installation on the old App is not touched.

## M18 (0.17.0): Databases: MariaDB and Valkey

Two more engines on M16's tables and routes: an append-only migration replaces the engine trigger. Each needs its
own pinned versions, password delivery, health check, dump format, link variables and VM proof; the PRD text is
written when this starts.

## Open items for a later milestone

- **Unattended reboot window**: the installer sets `Automatic-Reboot-Time "04:00"`, which is server time: UTC on
  Debian cloud images, so 11:00 in Jakarta, in the working day. Options: set the server's timezone at install,
  or make the reboot window configurable (owner note, 2026-12-15).
- **Installer `ignoreip` for the operator during the run** (owner decision 2026-12-15): the installer adds the
  SSH client's address (`SSH_CLIENT`/`SSH_CONNECTION`) to `ignoreip` of the `sshd` and `dermaga-panel` jails
  for the run and removes it at the end, also on failure (`trap`); red test first. Found in M12c: failed SSH
  attempts during "prove the new login" can ban the operator and cut the installer's session. Next milestone,
  unless an M12 `rc.3` is needed anyway.

- **Traefik joins each project's network, so that public apps can leave `web`** (owner decision 2026-12-30, after
  v0.18.0): closes the direct connections between public apps of different projects (`docs/THREAT-MODEL.md` §4, points 7
  and 14). Measure first: does Traefik need a restart when a project is added, does the visitor's real address stay right
  (`TRUSTED_PROXIES`), and how many networks can one container have.

- **A shutdown must not undo a move between networks** (found in the VM proof of v0.18.0, after v0.18.0): systemd stops
  the containers before dermaga, so a project that is leaving `web` at that moment goes back to `shared` and leaves only
  after the next start and a new look of ten minutes. Rule for the fix: a part whose container is gone is not a failure,
  because its next start follows the unit file; and while systemd is stopping, the project stays `leaving`.
- **Timers of scheduled tasks that were added after an update stay after `dermaga update rollback`** and fail each time
  they are due (found in the same proof). Going back should remove the timers that the restored database does not know.

## After 1.0.0

- **v1.1, scheduled backups** (`docs/PRD/summary.md` §7; databases ship in M16): r3p-dev/umimaclean is a test case (owner decision
  2026-12-03): a fresh deploy from zero as a beginner would do it, with PostgreSQL 18 + PostGIS 3.6 (extensions
  created by a superuser), its proof-photo uploads in a volume, secrets set in the panel, and data surviving a
  redeploy, a rollback and a reboot. Its OSRM container and scheduled jobs are answered in
  M17 (network aliases, internal-only apps, scheduled jobs on systemd timers). The M10b spike's reading of the repo is in `docs/evidence/M10/EVIDENCE.md`.
