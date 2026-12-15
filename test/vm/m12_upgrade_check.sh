#!/usr/bin/env bash
# Installer re-run on dermaga-vm under load (SETUP §6.3): oha at 50 req/s on the panel domain plus one new
# connection every 100 ms, while the release's install.sh runs with the test-only DNS/ACME keys; reports
# whether Traefik restarted (its InvocationID), the version after, and the load result.
#   test/vm/m12_upgrade_check.sh [VM] TAG PASSWORD_FILE DOMAIN
# The password goes to sudo on stdin, never in argv. The config file is removed afterwards.
set -Eeuo pipefail
vm=${1:-dermaga-vm}
tag=${2:?TAG} pwfile=${3:?PASSWORD_FILE} domain=${4:?DOMAIN}
ip=192.168.122.217
oha=${OHA:-tmp/tools/bin/oha}
secs=${LOAD_SECS:-240}
echo "date: $(date -Is)"
echo "hostname: $(hostname)"
echo "commit: $(git rev-parse --short HEAD)"
work=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"; ssh "$vm" "rm -f ~/m12-upgrade.conf ~/m12-install.sh" || true' EXIT
scp -q "$vm:.local/share/dermaga/traefik/pebble-minica.pem" "$work/ca.pem"
curl -sS -o /dev/null --max-time 10 --resolve "$domain:443:$ip" --cacert "$work/ca.pem" "https://$domain/" ||
  { echo "FAIL: the panel does not answer before the upgrade"; exit 1; }
before=$(ssh "$vm" 'systemctl --user show traefik.service -p InvocationID --value')
echo "dermaga before: $(ssh "$vm" '.local/bin/dermaga version')"

"$oha" -q 50 -c 5 -z "${secs}s" -w --no-tui --output-format json --cacert "$work/ca.pem" \
  --connect-to "$domain:443:$ip:443" "https://$domain/" >"$work/oha.json" 2>"$work/oha.err" &
oha_pid=$!
(
  end=$(($(date +%s) + secs))
  while (($(date +%s) < end)); do
    curl -s -o /dev/null -w '%{http_code}\n' --max-time 3 --resolve "$domain:443:$ip" --cacert "$work/ca.pem" "https://$domain/" || true
    sleep 0.1
  done >"$work/probe.txt"
) &
probe_pid=$!
sleep 10

echo "--- installer $tag (re-run)"
ssh "$vm" bash -s -- "$tag" <<'EOF'
set -euo pipefail
key=$(grep -m1 '^ssh-' ~/.ssh/authorized_keys)
cat >~/m12-upgrade.conf <<CONF
SSH_PUBLIC_KEY="$key"
SSH_PORT=4222
PUBLIC_ADDRESS=192.168.122.217
SUDO_PASSWORDLESS=no
DNS_RESOLVER=127.0.0.1:8053
ACME_CA=https://pebble:14000/dir
CONF
curl -fsSL "https://github.com/r3p-dev/dermaga/releases/download/$1/install.sh" -o ~/m12-install.sh
EOF
set +e
ssh "$vm" 'sudo -S -p "" bash ~/m12-install.sh --yes --config ~/m12-upgrade.conf' <"$pwfile" 2>&1 | sed 's/\x1b\[[0-9;]*m//g'
rc=${PIPESTATUS[0]}
set -e
echo "installer exit: $rc"

wait "$oha_pid" "$probe_pid" || true
after=$(ssh "$vm" 'systemctl --user show traefik.service -p InvocationID --value')
echo "dermaga after: $(ssh "$vm" '.local/bin/dermaga version')"
if [[ $before == "$after" ]]; then echo "Traefik restarted: no"; else echo "Traefik restarted: yes"; fi
ok=$(jq '[.statusCodeDistribution|to_entries[]|select(.key|test("^2"))|.value]|add // 0' "$work/oha.json")
bad=$(jq '[.statusCodeDistribution|to_entries[]|select(.key|test("^2")|not)|.value]|add // 0' "$work/oha.json")
errs=$(jq '[.errorDistribution[]]|add // 0' "$work/oha.json")
echo "oha 50 req/s ${secs}s: 2xx=$ok non-2xx=$bad errors=$errs codes=$(jq -c .statusCodeDistribution "$work/oha.json") errdist=$(jq -c .errorDistribution "$work/oha.json")"
echo "new connections every 100 ms: $(sort "$work/probe.txt" | uniq -c | tr '\n' ' ')"
# The panel goes through the daemon: while dermaga restarts onto the new binary the relay answers 502.
# Anything else (TLS or connection errors, other codes) means Traefik or the route broke.
other=$(jq '[.statusCodeDistribution|to_entries[]|select(.key|test("^(2|502)")|not)|.value]|add // 0' "$work/oha.json")
if [[ $rc == 0 && $errs == 0 && $other == 0 ]] && ! grep -qvE '^(200|502)$' "$work/probe.txt"; then
  echo "panel 502 while dermaga restarts: oha $((bad - other)), probe $(grep -c '^502$' "$work/probe.txt" || true)"
  echo "RESULT: PASS"
else
  echo "RESULT: FAIL"
  exit 1
fi
