#!/usr/bin/env bash
# test/vm/push_burst.sh - Replay 15 signed GitHub push deliveries on dermaga-vm
# to prove R1 (rate-limited bursts coalesce so the newest commit deploys).
# Reads the webhook secret in memory on the VM only; never prints or logs it.
set -euo pipefail

VM_HOST=dermaga-vm
if [[ $# -gt 0 && $1 != */* ]]; then
  VM_HOST=$1
  shift
fi
REPO=${1:?usage: $0 [VM_HOST] OWNER/REPO BRANCH FINAL_SHA [EARLIER_SHA]}
BRANCH=${2:?usage: $0 [VM_HOST] OWNER/REPO BRANCH FINAL_SHA [EARLIER_SHA]}
FINAL_SHA=${3:?usage: $0 [VM_HOST] OWNER/REPO BRANCH FINAL_SHA [EARLIER_SHA]}
EARLIER_SHA=${4:-$FINAL_SHA}

echo "=== Push Burst Check (R1) ==="
echo "Timestamp: $(date -Is)"
echo "Host:      $(hostname)"
echo "Commit:    $(git rev-parse --short HEAD)"
echo "Target:    $REPO ($BRANCH) -> $FINAL_SHA"

ssh "$VM_HOST" python3 - "$REPO" "$BRANCH" "$FINAL_SHA" "$EARLIER_SHA" <<'PY'
import base64
import hashlib
import hmac
import http.client
import json
import os
import socket
import sqlite3
import sys
import time
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

repo, branch, final_sha, earlier_sha = sys.argv[1:5]
data_dir = os.path.expanduser("~/.local/share/dermaga")
cfg_dir = os.path.expanduser("~/.config/dermaga")
key_path = os.path.join(cfg_dir, "master.key")
if not os.path.exists(key_path):
    key_path = os.path.join(data_dir, "master.key")
sock_path = os.path.join(os.environ.get("XDG_RUNTIME_DIR", f"/run/user/{os.getuid()}"), "dermaga", "panel.sock")

with open(key_path, "rb") as f:
    master_key = f.read()

conn = sqlite3.connect(os.path.join(data_dir, "dermaga.db"))
row = conn.execute("SELECT value FROM settings WHERE key = 'github_webhook_secret_encrypted'").fetchone()
if not row or not row[0]:
    sys.exit("ERROR: github_webhook_secret_encrypted not set in dermaga.db")

raw = base64.b64decode(row[0])
secret = AESGCM(master_key).decrypt(raw[:12], raw[12:], b"github_webhook_secret_encrypted")

class UnixHTTPConnection(http.client.HTTPConnection):
    def __init__(self, path):
        super().__init__("localhost")
        self._path = path
    def connect(self):
        s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        s.connect(self._path)
        self.sock = s

ts = int(time.time())
saw_429 = False
for i in range(15):
    sha = final_sha if i == 14 else earlier_sha
    delivery_id = f"burst-{ts}-{i}"
    body = json.dumps({
        "ref": f"refs/heads/{branch}",
        "after": sha,
        "deleted": False,
        "head_commit": {"message": f"burst push {i}"},
        "repository": {"full_name": repo},
        "commits": [],
    }).encode()
    sig = "sha256=" + hmac.new(secret, body, hashlib.sha256).hexdigest()
    c = UnixHTTPConnection(sock_path)
    c.request("POST", "/hooks/github-app", body=body, headers={
        "Content-Type": "application/json",
        "X-GitHub-Delivery": delivery_id,
        "X-GitHub-Event": "push",
        "X-Hub-Signature-256": sig,
    })
    resp = c.getresponse()
    resp.read()
    c.close()
    if resp.status == 429:
        saw_429 = True
    print(f"delivery_id={delivery_id} sha={sha[:8]} status={resp.status}")
    if resp.status not in (202, 429):
        sys.exit(f"ERROR: unexpected status {resp.status} for {delivery_id}")

if not saw_429:
    sys.exit("ERROR: expected at least one 429 during 15-push burst")

owner, name = repo.split("/", 1)
app_row = conn.execute("SELECT id FROM apps WHERE repo_owner = ? AND repo_name = ?", (owner, name)).fetchone()
if not app_row:
    sys.exit(f"ERROR: app for {repo} not found")
app_id = app_row[0]

deadline = time.time() + 180
while time.time() < deadline:
    dep = conn.execute(
        "SELECT release_number, status, commit_hash FROM deployments WHERE app_id = ? ORDER BY release_number DESC LIMIT 1",
        (app_id,),
    ).fetchone()
    if dep and dep[1] == "active" and dep[2] == final_sha:
        print(f"PASS: latest active release r{dep[0]} deployed commit {dep[2]}")
        sys.exit(0)
    time.sleep(2)

dep = conn.execute(
    "SELECT release_number, status, commit_hash FROM deployments WHERE app_id = ? ORDER BY release_number DESC LIMIT 1",
    (app_id,),
).fetchone()
sys.exit(f"FAIL: timed out waiting for {final_sha}; latest={dep}")
PY

echo "--- Full HTTPS path check (Traefik -> hook-relay -> panel.sock, panel domain) ---"
ssh "$VM_HOST" python3 - "$REPO" <<'PY'
import base64, hashlib, hmac, json, os, sqlite3, subprocess, sys, time
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

repo = sys.argv[1]
data_dir = os.path.expanduser("~/.local/share/dermaga")
cfg_dir = os.path.expanduser("~/.config/dermaga")
key_path = os.path.join(cfg_dir, "master.key")
if not os.path.exists(key_path):
    key_path = os.path.join(data_dir, "master.key")
with open(key_path, "rb") as f:
    master_key = f.read()
conn = sqlite3.connect(os.path.join(data_dir, "dermaga.db"))
# the webhook lives on the panel domain since M12b; an rc.6 server not yet moved still uses its hook domain
row = conn.execute("SELECT value FROM settings WHERE key = 'panel_domain'").fetchone() or \
    conn.execute("SELECT value FROM settings WHERE key = 'hook_domain'").fetchone()
hook_domain = row[0]
enc = conn.execute("SELECT value FROM settings WHERE key = 'github_webhook_secret_encrypted'").fetchone()[0]
raw = base64.b64decode(enc)
secret = AESGCM(master_key).decrypt(raw[:12], raw[12:], b"github_webhook_secret_encrypted")

delivery_id = f"https-path-{int(time.time())}"
body = json.dumps({"zen": "full-path-check", "repository": {"full_name": repo}}).encode()
sig = "sha256=" + hmac.new(secret, body, hashlib.sha256).hexdigest()
ca = os.path.join(data_dir, "traefik", "pebble-minica.pem")
res = subprocess.run([
    "curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}",
    "--resolve", f"{hook_domain}:443:127.0.0.1", "--cacert", ca,
    "-H", "Content-Type: application/json",
    "-H", f"X-GitHub-Delivery: {delivery_id}",
    "-H", "X-GitHub-Event: ping",
    "-H", f"X-Hub-Signature-256: {sig}",
    "--data-binary", "@-",
    f"https://{hook_domain}/hooks/github-app",
], input=body, capture_output=True, check=True)
code = res.stdout.decode().strip()
print(f"https_delivery_id={delivery_id} hook_domain={hook_domain} status={code}")
if code != "202":
    sys.exit(f"ERROR: expected 202 via https://{hook_domain}, got {code}")
PY
