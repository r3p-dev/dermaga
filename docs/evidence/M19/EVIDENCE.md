# Evidence: M19 (0.18.0) — UI rewrite and project networks: VM proof

Builds under review: `v0.17.1-51-g627dc8c` and `v0.17.1-54-g1152b17`, both from `make release` in a clean clone. Between them
only the clean-up estimate, the wait of missed jobs, one text in the panel and documents differ. SHA-256 of
`dermaga-linux-amd64` at `1152b17`: `c0e16e8b3fd4677fc94cba97be65b7d58e70a6fc49eeb3bb0a1e3bb3ea3bb46c`. GitHub CI on `1152b17`:
run 52662458033, green. Server: `dermaga-vm`, Podman 5.4.2, 2026-12-30, times in UTC. Logs: `tmp/evidence/v018/final/`.

## Acceptance criteria

| Criterion | Build | Status | Result | Log |
| --- | --- | --- | --- | --- |
| Update from the published 0.17.1 with traffic | both | PASS | 16 s; no container or Traefik restart; the open database connection stayed; 0 failed requests | `01`, `15` |
| Projects leave `web` (NET-1) | 627dc8c | PASS | 2 of 9,516 requests failed: a 502 when `testapp` moved, a 503 when the database of `umimaclean` moved | `02`, `06` |
| Isolation, all projects separate (NET-1) | 1152b17 | PASS | 34 of 34 tries across projects as expected: databases and private apps closed; public apps open only in `web` and by container name | `25` |
| Same name in two projects, separate and while both share `web` (NET-3) | both | PASS | each `web` reached its own `db`, 3 of 3 times | `03`, `16`, `25` |
| A name from before the update in another project (NET-3) | 1152b17 | PASS | refused 5 of 5 times, with the project that uses it | `16` |
| A project with a link stays shared | 1152b17 | PASS | both sides named, with the variable | `19` |
| Reboot during the watch | 1152b17 | PASS | networks, `strict` and names right, all apps up | `17` |
| Reboot while a project leaves `web` | 1152b17 | PASS with a limit | `umimaclean` went on and finished; `Default` went back to `shared`, and left by itself 10 min 9 s after the next start | `20`–`23` |
| A stopped app stays stopped (RUN-4) | both | PASS | after a restart of dermaga and both reboots | `12`, `17`, `20` |
| A job missed during a reboot (JOB-3) | 1152b17 | PASS | ran exactly once after the boot, in two apps | `17` |
| Internal address after a rename (APP-17) | 627dc8c | PASS | new and old name answer from another container of the project | `07` |
| Step times of a build from GitHub (DEP-10) | 627dc8c | PASS | code 1.6 s, build 0.5 s, test 2.3 s, live 4.2 s | `07` |
| Database password with a connected app (DEC-58) | 627dc8c | PASS | 10 s; the app has the new one, the old one is refused | `10` |
| Website picture behind Traefik (DEC-65) | 627dc8c | PASS | JPEG, 49 KB | `07` |
| Database port through an SSH tunnel (DEC-59) | 627dc8c | PASS | listens on `127.0.0.1` only; closed from outside; gone when switched off | `11` |
| Move an app that needs its database (PRJ-5) | 627dc8c | PASS | the copy failed and the app went back with its connections; then stop, move, connect, start | `10` |
| Clean-up estimate (DISK-3) | 1152b17 | PASS | 89.12 MB promised, 89.24 MB freed; every version and container still there | `18` |
| Back to 0.17.1 and forward again | both | PASS | `1152b17`: 1 of 2,115 requests failed (502). An app with a version from after the update went back to its old one: about 2 s of 502 | `14`, `26` |
| The panel's Update button | — | NOT RUN | needs the published release; first step for the owner after the tag | — |

### Default finishes by itself: 23-default-finishes-after-a-start.log

```text
restart of dermaga 03:34:19.251
03:44:28 [('Default', 'leaving', ''), ('umimaclean', 'own', ''), ('other', 'own', '')]
03:44:29 [('Default', 'own', ''), ('umimaclean', 'own', ''), ('other', 'own', '')]
```

### The missed job: 17-reboot-1-during-the-watch.log

```text
02:48:50.948
panel answers 02:49:13
run umimaclean schedule succeeded 2026-12-30T02:49:14.253155481Z 2026-12-30T02:49:14.616962870Z Wed Dec 30 09:49:14 WIB 2026
run testapp schedule succeeded 2026-12-30T02:49:14.252470059Z 2026-12-30T02:49:14.655852452Z Wed Dec 30 02:49:14 UTC 2026
run umimaclean schedule succeeded 2026-12-30T02:48:00.758072890Z 2026-12-30T02:48:01.005985083Z Wed Dec 30 09:48:00 WIB 2026
run testapp schedule succeeded 2026-12-30T02:48:00.757767799Z 2026-12-30T02:48:00.977763924Z Wed Dec 30 02:48:00 UTC 2026
```

## Decisions & deviations

- The owner accepted for v0.18.0 that public apps of different projects reach each other over `web`
  (`docs/THREAT-MODEL.md` §4, point 7).
- Two bugs were found and fixed during the proof: the clean-up estimate (Podman 5.4.2 crashes on a container without an
  image) and missed jobs that were lost after a boot.
- `sudo` was used only for the two reboots, with the owner's approval.
- After the proof the VM is back on the published 0.17.1 with its own data (`28`).

## Known limitations / deferred

- A shutdown in the seconds in which a project leaves `web` delays that project until about ten minutes after the next
  start (`docs/PLAN.md`, "Open items for a later milestone").
- Going back leaves the timers of tasks that were added after the update (same list).
- A container cannot reach the server's own address (`24`): inside the containers' network that address is local. This is
  how rootless Podman works, since before 0.18.0 (see M8). The internet, and the host through `host.containers.internal`,
  are reachable. It was open in the first run only because the VM had no address yet when its containers started.
- Short losses of the internet in `27` were on the host in the same seconds, so not in dermaga.
