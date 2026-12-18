# dermaga: Product Requirements (summary)

The product requirements define **what** dermaga does. They are split by area:

| File                     | Covers                                                                                                   |
| ------------------------ | -------------------------------------------------------------------------------------------------------- |
| `summary.md` (this file) | Product, goals, principles, the user, glossary, the v1.0.0 journey, scope                                |
| `shared.md`              | Rules every area depends on: panel behavior, server commands, audit log, non-functional requirements, release criteria |
| `install-and-access.md`  | Before install, the installer, host hardening, lockout guard, laptop access, admin login, moving from `vps-setup.sh`, the public panel |
| `apps.md`                | Projects, GitHub App, the new-app wizard, app settings, domains and HTTPS, headers and middleware, deploys, logs, image sources, volumes, databases, networking, scheduled jobs |
| `server.md`              | Dashboard, app status and restart, disk protection, `doctor`, updating dermaga                           |

Requirement IDs (`DEP-3`, `TLS-2`, …) are unique across all files. `docs/PLAN.md`, tests and evidence
files refer to them. Security rules are in `docs/ARCHITECTURE.md` §1.2 (`NFR-1`).

---

## 1. Product

**dermaga** (Indonesian for "pier") turns **one fresh Debian 13 VPS** into a hardened, ready-to-use
host, and then lets its owner deploy web apps from GitHub **from a web panel**, again and again,
without memorising commands or editing files. Think "Vercel, but on my own VPS": connect GitHub, pick
a repo, choose a domain, press Deploy. `git push` does the rest.

dermaga runs **only on the server**. After install, the user needs only a browser; `ssh` is for recovery.

## 2. Goals for v1.0.0

1. A fresh VPS is secure and ready after one command, with no file to fill in and no way to lock
   yourself out. The command asks for the panel domain and one password; the panel is then live on that
   domain with HTTPS.
2. Connecting GitHub, creating an app and every change after it (env, domains, headers, middleware,
   redeploy, rollback) are done in the panel. **There is no CLI to learn.**
3. `git push` → live, with zero failed requests during the switch; a broken commit never takes a site
   down.
4. dermaga keeps the server healthy on its own (certificates, disk, crashed apps) and tells the user
   in the panel when something needs them.
5. dermaga stays small: the VPS's memory belongs to the apps.

## 3. Principles

These decide every trade-off. No requirement elsewhere overrides them.

1. **Web UI only.** Every task is done in the panel. The only shell commands are the installer and
   three recovery commands (`SRV-1`).
2. **Never assume the user knows what to do.** Every step that needs something from the user (an SSH
   key, a DNS record, a click on GitHub) explains what, why and how, where it is needed, and checks the
   result when it can.
3. **Secure from the first minute, by default.** The panel is served only over HTTPS on its own domain,
   and only once an admin password exists (set by the installer); there is no setup window.
4. **A broken change never takes a site down.**
5. **Honest.** The panel shows only what the server returned.
6. **Small.** As little memory at idle as possible.
7. **No files to fill in.** Safe defaults everywhere; questions only where no safe default exists.

## 4. The user

One person per server. No teams, no roles.

1. **The owner first**: one developer with one VPS who wants a Vercel-like experience on rootless
   Podman, with a panel on their own domain.
2. **Then people who are not experts**: they may not know what an SSH key, a DNS record or a
   Containerfile is, and need every step explained.

## 5. Glossary

Use these words consistently in code, UI and docs.

| Term         | Meaning                                                                                          |
| ------------ | ------------------------------------------------------------------------------------------------ |
| server       | The VPS, and the one Linux user `server` that owns everything on it                              |
| panel        | The web UI, served by the daemon through Traefik on the panel domain (HTTPS); also on `127.0.0.1:7070` through `ssh` for recovery |
| daemon       | The dermaga systemd user service                                                                 |
| GitHub App   | The private GitHub App dermaga creates for this server; it can read the repos the user picks      |
| app          | One container built from a GitHub repo or pulled from a public container image, listening on one port, on one or more domains or only inside the server |
| job          | A command run inside an app's live container on a schedule or by **Run now** |
| database     | One managed PostgreSQL container with its own volume, created in a project, reachable only by apps on this server; never public |
| release      | One built image of an app, identified by its commit                                              |
| deployment   | One attempt to make a release live, with a status and a log                                      |
| live release | The release currently serving an app's domains                                                   |
| route        | Traefik's configuration for an app: domains, certificates, headers, middleware                   |
| panel domain | The public domain the panel is served on, set at install; GitHub sends push events to `/hooks/github-app` on it |
| master key   | The key that encrypts dermaga's secrets at rest                                                  |

## 6. The v1.0.0 journey

Tested end to end on a fresh Debian 13 VM.

1. **Before install**: the README tells the user to add their laptop's SSH key when creating the VPS,
   with a guide for people without a key (`INST-1`).
2. **A record**: point the panel domain at the server.
3. **Install**: log in as the provider says, run one command.
4. The installer reuses the SSH key just used to log in (Enter to accept) or guides the user to paste
   one; asks for the SSH port, the panel domain (checked against this server's address before anything
   changes), one password for sudo and the panel, and optionally an e-mail for Let's Encrypt; nothing
   about GitHub.
5. It hardens the server and installs everything. It closes the old way in only after a successful
   login with the new key on the new port.
6. It prints the panel URL (`https://<panel domain>`) and the laptop command for SSH access.
7. Open the panel URL and log in with the password from the installer.
8. **First login**: the panel offers 2FA (TOTP); a banner stays until it is on.
9. **Connect GitHub** with one button: a private GitHub App for this server; the user picks the repos.
10. **Project**: create one, or use "Default"; add services.
11. **New app**: repo → branch → suggested Containerfile and port → env (runtime and build time) →
    domain with a DNS check → Deploy, with a live build log. HTTPS is issued automatically.
12. Every later change is a form.
13. `git push` → live, zero failed requests. A bad push leaves the old release serving; one click
    rolls back.

## 7. Scope

**First goal** (2026-12-13): umimaclean (app + PostgreSQL/PostGIS + OSRM) live on dermaga, built in the
order of `docs/PLAN.md` (M12–M17: install and access, UI shell, projects, image source and volumes,
databases, then umimaclean's own needs in M17: internal services, files in volumes, restoring a dump, scheduled jobs).

**After v1.0.0** (not committed; each gets its own PRD section first). Roughly in this order:

- **Scheduled backups** (restic to S3-compatible storage), restore from the panel and disaster recovery.
  Databases ship before them, in 0.15.0, with a manual **Download dump** (`DB-7`): until scheduled backups
  exist, the owner keeps copies by downloading dumps, and the panel says so.
- **MariaDB and Valkey** as further database engines (planned after umimaclean is live, `docs/PLAN.md`).
- **v1.1: build secrets** (`--secret` mounts for `RUN --mount=type=secret` during container builds; deferred from v1.0.0).
- Notifications (ntfy, Telegram, Discord); metrics history and traffic charts; exporting and importing
  the configuration; a template catalog; deploy keys as an alternative to
  the GitHub App; a CI gate (deploy after a GitHub Actions workflow succeeds); building without a
  Containerfile; Tailscale as an extra way to the panel; an environments UI (staging).

**Out of scope for v1.0.0**: everything above, plus Git submodules and Git LFS (detected in the wizard with a warning, `WIZ-3`); a user-facing CLI; multi-user, teams, SSO; more
than one server; Docker Compose; Kubernetes; preview environments; non-GitHub Git providers; hosts
other than Debian 13; a dermaga client on the laptop; telemetry or automatic
update checks; a UI language other than English.
