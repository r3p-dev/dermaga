#!/usr/bin/env bash
# GHA-9 on dermaga-vm: one signed push delivery to https://<panel domain>/hooks/github-app, through
# Traefik, hook-relay and panel.sock, deploys the commit. The webhook secret is decrypted in memory on
# the VM and never printed. Negative control first: the same body with one byte changed gets 401 and
# starts nothing. Needs a connected GitHub App and an app built from REPO (owner steps).
#
#   test/vm/m12_push_check.sh [VM] OWNER/REPO BRANCH SHA
set -Eeuo pipefail
vm=dermaga-vm
if [[ $# -eq 4 ]]; then vm=$1; shift; fi
repo=${1:?OWNER/REPO}
branch=${2:?BRANCH}
sha=${3:?SHA}
echo "date: $(date -Is)"
echo "hostname: $(hostname)"
echo "commit: $(git rev-parse --short HEAD)"
ssh "$vm" python3 - "$repo" "$branch" "$sha" <<'PY'
import base64, hashlib, hmac, json, os, sqlite3, subprocess, sys, time
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

repo, branch, sha = sys.argv[1:4]
data = os.path.expanduser("~/.local/share/dermaga")
key = os.path.expanduser("~/.config/dermaga/master.key")
if not os.path.exists(key):
    key = os.path.join(data, "master.key")
db = sqlite3.connect(os.path.join(data, "dermaga.db"))
setting = lambda k: (db.execute("SELECT value FROM settings WHERE key = ?", (k,)).fetchone() or [""])[0]
domain = setting("panel_domain")
raw = base64.b64decode(setting("github_webhook_secret_encrypted"))
secret = AESGCM(open(key, "rb").read()).decrypt(raw[:12], raw[12:], b"github_webhook_secret_encrypted")
owner, name = repo.split("/", 1)
app = db.execute("SELECT id, name FROM apps WHERE repo_owner = ? AND repo_name = ?", (owner, name)).fetchone()
if not domain or not app:
    sys.exit(f"FAIL: panel domain {domain!r}, app for {repo}: {app}")
print(f"panel domain {domain}, app {app[1]}, webhook URL setting {setting('github_webhook_url')}")

def latest():
    return db.execute("SELECT release_number, status, commit_hash FROM deployments WHERE app_id = ? "
                      "ORDER BY release_number DESC LIMIT 1", (app[0],)).fetchone()

def post(body, sig, delivery):
    out = subprocess.run(["curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}",
        "--resolve", f"{domain}:443:127.0.0.1", "--cacert", os.path.join(data, "traefik", "pebble-minica.pem"),
        "-H", "Content-Type: application/json", "-H", f"X-GitHub-Delivery: {delivery}",
        "-H", "X-GitHub-Event: push", "-H", f"X-Hub-Signature-256: {sig}",
        "--data-binary", "@-", f"https://{domain}/hooks/github-app"], input=body, capture_output=True)
    return out.stdout.decode().strip() or out.stderr.decode().strip()

ts = int(time.time())
body = json.dumps({"ref": f"refs/heads/{branch}", "after": sha, "deleted": False,
    "head_commit": {"id": sha, "message": "m12 signed push"}, "repository": {"full_name": repo},
    "commits": []}).encode()
sig = "sha256=" + hmac.new(secret, body, hashlib.sha256).hexdigest()
before = latest()
tampered = body.replace(b"m12 signed push", b"m12 signed pusH")
code = post(tampered, sig, f"m12-tampered-{ts}")
time.sleep(3)
print(f"control: tampered body -> {code}; latest release {latest()}")
if code != "401" or latest() != before:
    sys.exit("FAIL: control: a tampered delivery must get 401 and start nothing")
print("PASS  control: tampered delivery refused, nothing started")
code = post(body, sig, f"m12-push-{ts}")
print(f"signed push -> {code}")
if code != "202":
    sys.exit("FAIL: signed push not accepted")
deadline = time.time() + 600
while time.time() < deadline:
    dep = latest()
    if dep and dep[1] == "active" and dep[2] == sha:
        print(f"PASS  release r{dep[0]} active with {sha[:12]}")
        print("RESULT: PASS")
        sys.exit(0)
    time.sleep(3)
sys.exit(f"FAIL: {sha[:12]} not active after 10 minutes; latest {latest()}")
PY
