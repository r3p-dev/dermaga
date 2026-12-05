#!/usr/bin/env bash
# test/vm/rel11_from_v0100.sh - Prove REL-11 (v0.10.0 -> TARGET_TAG installer re-run, UPD-4)
# on the migrated dermaga-vm under oha load, including the real Traefik v3.7.19 -> v3.7.20 pull
# and restart. Restores Pebble/traefik.yml marker via trap on both success and failure.
set -euo pipefail

VM_HOST="${VM_HOST:-dermaga-vm}"
if [[ $# -gt 0 && $1 != v* ]]; then
  VM_HOST=$1
  shift
fi
TARGET_TAG="${1:-v1.0.0-rc.3}"
SUDO_PASS_FILE="${DERMAGA_SUDO_PASS_FILE:-tmp/evidence/M5/vm-sudo-pass.txt}"
LOAD_SECS="${LOAD_SECS:-180}"

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_DIR"
D=tmp/evidence/M11/vm
CA=$D/pebble-roots.pem
hosts=(portfolio.dermaga.test kapturae.dermaga.test)

echo "=== REL-11: v0.10.0 -> $TARGET_TAG on $VM_HOST ==="
echo "Timestamp: $(date -Is)"
echo "Host:      $(hostname)"
echo "Commit:    $(git rev-parse --short HEAD)"

probe_pid=""
cleanup() {
  if [[ -n $probe_pid ]] && kill -0 "$probe_pid" 2>/dev/null; then
    kill "$probe_pid" 2>/dev/null || true
    wait "$probe_pid" 2>/dev/null || true
  fi
  rm -f "$D/oha-rel11.pids" 2>/dev/null || true
  ssh "$VM_HOST" 'rm -f /tmp/dermaga-rel11-install.conf /tmp/dermaga-v0100 /tmp/v0100-sums.txt /tmp/dermaga-rc-install.sh' 2>/dev/null || true
  # Always restore Pebble traefik.yml (with marker via DERMAGA_ACME_CA) on exit/failure.
  test/vm/setup_pebble.sh "$VM_HOST" up >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "--- 1. Prepare genuine v0.10.0 state (binary + Traefik v3.7.19, v3.7.20 removed) ---"
ssh "$VM_HOST" bash -s <<'EOF'
set -euo pipefail
mkdir -p /tmp
curl -fsSL https://github.com/r3p-dev/dermaga/releases/download/v0.10.0/dermaga-linux-amd64 -o /tmp/dermaga-v0100
curl -fsSL https://github.com/r3p-dev/dermaga/releases/download/v0.10.0/checksums.txt -o /tmp/v0100-sums.txt
want=$(awk '/dermaga-linux-amd64$/{print $1}' /tmp/v0100-sums.txt)
got=$(sha256sum /tmp/dermaga-v0100 | awk '{print $1}')
[ "$want" = "$got" ] || { echo "v0.10.0 checksum mismatch"; exit 1; }
chmod +x /tmp/dermaga-v0100

# Strip dermaga marker from traefik.yml temporarily so v0.10.0 (which ignores DERMAGA_ACME_CA)
# does not overwrite it back to Let's Encrypt.
sed -i '1{/^# managed by dermaga/d}' ~/.local/share/dermaga/traefik/traefik.yml

mv /tmp/dermaga-v0100 ~/.local/bin/dermaga
systemctl --user restart dermaga.service
~/.local/bin/dermaga reconcile
systemctl --user restart traefik.service

# Remove v3.7.20 image so TARGET_TAG must pull it for real during the upgrade.
v3720="docker.io/library/traefik@sha256:8301d6f60957a422f98918aacf2b01482abde3e74ead3719aabdb7c64045fe28"
podman untag "$v3720" 2>/dev/null || true
podman image rm "$v3720" 2>/dev/null || true
EOF

echo "--- 2. Verify genuine v0.10.0 state ---"
ssh "$VM_HOST" bash -s <<'EOF'
set -euo pipefail
~/.local/bin/dermaga version
podman ps --filter name=^traefik$ --format "{{.Names}} {{.Image}} {{.Status}}"
~/.local/bin/dermaga doctor || true
EOF

t0=$(ssh "$VM_HOST" 'systemctl --user show traefik.service -p InvocationID --value')
echo "traefik InvocationID before: $t0"

echo "--- 3. Start oha load (${LOAD_SECS}s) + probe, then run $TARGET_TAG installer (UPD-4) ---"
$D/load.sh start rel11 "$LOAD_SECS" "$CA" "${hosts[@]}"
$D/probe.sh rel11 "$LOAD_SECS" "$CA" "${hosts[@]}" &
probe_pid=$!
sleep 8

# Remove unmarked traefik.yml so TARGET_TAG renders it with DERMAGA_ACME_CA + marker,
# pulls v3.7.20 while v3.7.19 serves, then restarts Traefik once.
ssh "$VM_HOST" 'rm -f ~/.local/share/dermaga/traefik/traefik.yml'

sudo_pw=$(tr -d '\n' < "$SUDO_PASS_FILE")
ssh "$VM_HOST" bash -s -- "$TARGET_TAG" "$sudo_pw" <<'EOF'
set -euo pipefail
tag=$1 pw=$2
pub_key=$(grep -m1 '^ssh-' ~/.ssh/authorized_keys)
cat > /tmp/dermaga-rel11-install.conf <<CONF
SSH_PUBLIC_KEY="$pub_key"
SSH_PORT=4222
PUBLIC_ADDRESS=192.168.122.217
SUDO_PASSWORDLESS=no
CONF
curl -fsSL "https://github.com/r3p-dev/dermaga/releases/download/$tag/install.sh" -o /tmp/dermaga-rc-install.sh
printf '%s\n' "$pw" | sudo -S bash /tmp/dermaga-rc-install.sh --yes --config /tmp/dermaga-rel11-install.conf
EOF

echo "--- 4. Wait for Traefik image pull + restart onto v3.7.20 ---"
for _ in $(seq 60); do
  img=$(ssh "$VM_HOST" 'podman ps --filter name=^traefik$ --format "{{.Image}}"')
  [[ $img == *"8301d6f60957a422"* ]] && break
  sleep 2
done

wait "$probe_pid"
probe_pid=""

t1=$(ssh "$VM_HOST" 'systemctl --user show traefik.service -p InvocationID --value')
echo "=== after ==="
ssh "$VM_HOST" '"$HOME/.local/bin/dermaga" version; podman ps --filter name=^traefik$ --format "{{.Names}} {{.Image}} {{.Status}}"; head -n 1 "$HOME/.local/share/dermaga/traefik/traefik.yml"'
echo "Traefik restarted: $([ "$t0" = "$t1" ] && echo no || echo YES)"
$D/probe-summary.py "$D/probe-rel11.txt"
$D/load.sh report rel11 "${hosts[@]}" || true
