#!/usr/bin/env bash
# Local ACME for dermaga-vm; tests never use Let's Encrypt (DEC-44). Idempotent.
#
#   test/vm/setup_pebble.sh [VM_HOST] [up|down]      (default: dermaga-vm up)
#   PEBBLE_VALIDITY_SECONDS=300 test/vm/setup_pebble.sh   short certificates, to see the TLS-4 warning;
#                                                         run without it afterwards (default 7776000, 90 days)
#
# up starts, on podman network `web`:
#   pebble            Pebble with real validation: HTTP-01 on port 80 of the domain's A record
#   pebble-dns        pebble-challtestsrv, Pebble's DNS. Working test domains point to
#                     host.containers.internal (169.254.1.2): inside the rootless netns the VM's own
#                     address is local, so only that address reaches the host's sockets (M8 spike)
#   dermaga-test-dns  pebble-challtestsrv for dermaga's DNS check, on 127.0.0.1:8053 (VM loopback only),
#                     used through the user drop-in dermaga.service.d/90-test-dns.conf
#                     (DERMAGA_DNS_RESOLVER; `dermaga doctor` warns while it is set)
# then points Traefik's `le` resolver to Pebble through the same drop-in (DERMAGA_ACME_CA, root in
# ~/.local/share/dermaga/traefik/acme-ca.pem): dermaga renders traefik.yml itself and keeps managing
# Traefik (owner decision, M11; `dermaga doctor` warns), and replays the DNS records kept by test/vm/test_dns.sh.
# On a server still on vps-setup.sh's layout, its YAML traefik.yml is edited instead.
# Containers are recreated only when missing or their config changed: a new Pebble forgets every
# account and order (Traefik's account is then dropped from acme.json and Traefik restarted, so it
# registers again), and a new root signs the next certificates (the roots are collected in
# ~/.local/share/dermaga/traefik/pebble-minica.pem).
#
# down removes the three containers, the drop-in, acme-ca.pem and the record list, and restarts dermaga,
# which renders traefik.yml for Let's Encrypt again (Traefik restarts once).
set -Eeuo pipefail

VM_HOST="${1:-dermaga-vm}"
ACTION="${2:-up}"
VALIDITY="${PEBBLE_VALIDITY_SECONDS:-7776000}"
[[ $VALIDITY =~ ^[1-9][0-9]{1,8}$ ]] || { echo "PEBBLE_VALIDITY_SECONDS must be a number of seconds" >&2; exit 2; }
PEBBLE_IMAGE="ghcr.io/letsencrypt/pebble:2.10.3@sha256:0c81f05db371f436c97fb894bd6d2ab8fc9c8e2ce40f8bef8a8e15941bcd75ef"
DNS_IMAGE="ghcr.io/letsencrypt/pebble-challtestsrv:2.10.3@sha256:0152c8cb506e2ecba2900ed47d23932e27e3e6575a7d2c8ef93c7719ee3dea4c"

echo "date: $(date -Is)  host: $(hostname)  commit: $(git rev-parse --short HEAD 2>/dev/null || echo none)  action: $ACTION  validity: ${VALIDITY}s"

case $ACTION in
up | down) ;;
*)
  echo "usage: $0 [VM_HOST] [up|down]" >&2
  exit 2
  ;;
esac

ssh "$VM_HOST" bash -s -- "$ACTION" "$PEBBLE_IMAGE" "$DNS_IMAGE" "$VALIDITY" <<'EOF'
set -Eeuo pipefail
action=$1 pebble_image=$2 dns_image=$3 validity=$4
state=~/.config/dermaga-test
dropin_dir=~/.config/systemd/user/dermaga.service.d
dropin=$dropin_dir/90-test-dns.conf
traefik_dir=~/.local/share/dermaga/traefik
# A server still on vps-setup.sh's layout (migration rehearsal: before the cutover and after a
# rollback): its traefik.yml is YAML, the dynamic folder is the only extra mount, acme.json is in a volume.
vps=no
# (dermaga may already be installed alongside: the running Traefik's unit decides)
if grep -q '^# Managed by vps-setup.sh' ~/.config/containers/systemd/traefik.container 2>/dev/null; then
  vps=yes
  traefik_dir=~/.config/traefik
fi

if [ "$action" = down ]; then
  podman rm -f pebble pebble-dns dermaga-test-dns >/dev/null 2>&1 || true
  rm -rf "$state" "$traefik_dir/acme-ca.pem"
  if [ -f "$dropin" ]; then
    rm -f "$dropin"
    rmdir "$dropin_dir" 2>/dev/null || true
    systemctl --user daemon-reload
    systemctl --user restart dermaga.service
  fi
  echo "removed: pebble, pebble-dns, dermaga-test-dns, $dropin, $state"
  echo "leftovers: $(podman ps -a --format '{{.Names}}' | grep -cE '^(pebble|pebble-dns|dermaga-test-dns)$' || true) containers," \
    "drop-in $([ -e "$dropin" ] && echo present || echo absent)"
  exit 0
fi

mkdir -p "$state"
cat > "$state/pebble-config.json.new" <<'JSON'
{
  "pebble": {
    "listenAddress": "0.0.0.0:14000",
    "managementListenAddress": "0.0.0.0:15000",
    "certificate": "test/certs/localhost/cert.pem",
    "privateKey": "test/certs/localhost/key.pem",
    "httpPort": 80,
    "tlsPort": 443,
    "ocspResponderURL": "",
    "externalAccountBindingRequired": false,
    "domainBlocklist": ["blocked.dermaga.test"],
    "retryAfter": { "authz": 3, "order": 5 },
    "keyAlgorithm": "ecdsa",
    "profiles": { "default": { "description": "certificate lifetime from setup_pebble.sh", "validityPeriod": 7776000 } }
  }
}
JSON
sed -i "s/\"validityPeriod\": 7776000/\"validityPeriod\": $validity/" "$state/pebble-config.json.new"
mv "$state/pebble-config.json.new" "$state/pebble-config.json"
want=$(sha256sum < "$state/pebble-config.json" | cut -c1-16)

# ensure NAME LABEL-VALUE ARGS... : (re)create the container unless it runs with the same label.
ensure() {
  local name=$1 tag=$2
  shift 2
  if [ "$(podman inspect "$name" --format '{{index .Config.Labels "dermaga-test"}} {{.State.Running}}' 2>/dev/null)" = "$tag true" ]; then
    echo "$name: up to date"
    return
  fi
  podman rm -f "$name" >/dev/null 2>&1 || true
  podman run -d --name "$name" --network web --label "dermaga-test=$tag" "$@" >/dev/null
  echo "$name: started"
}
dns_args=(-defaultIPv4 "" -defaultIPv6 "" -management :8055 -dnsserver :8053 -http01 "" -https01 "" -tlsalpn01 "" -doh "")
ensure pebble-dns "$dns_image" "$dns_image" "${dns_args[@]}"
ensure dermaga-test-dns "$dns_image" -p 127.0.0.1:8053:8053/udp -p 127.0.0.1:8053:8053/tcp "$dns_image" "${dns_args[@]}"
ensure pebble "$pebble_image-$want" -v "$state/pebble-config.json:/cfg/pebble-config.json:ro" "$pebble_image" \
  -config /cfg/pebble-config.json -dnsserver pebble-dns:8053 -strict=false

pip=""
for _ in $(seq 1 30); do
  pip=$(podman inspect pebble --format '{{(index .NetworkSettings.Networks "web").IPAddress}}' 2>/dev/null || true)
  if [ -n "$pip" ] && podman unshare --rootless-netns curl -fsSk --max-time 3 "https://$pip:15000/roots/0" -o "$state/root.pem"; then
    break
  fi
  sleep 1
done
[ -s "$state/root.pem" ] || { echo "pebble did not start" >&2; exit 1; }

# Roots of every Pebble run, so certificates issued before a restart still verify.
touch "$traefik_dir/pebble-minica.pem"
if ! grep -qF "$(sed -n 2p "$state/root.pem")" "$traefik_dir/pebble-minica.pem"; then
  cat "$state/root.pem" >> "$traefik_dir/pebble-minica.pem"
  echo "pebble root added to $traefik_dir/pebble-minica.pem"
fi
if [ "$vps" = yes ]; then
  # the file provider reads only .yml/.yaml/.toml, so the CA can sit in the mounted dynamic folder
  podman cp pebble:/test/certs/pebble.minica.pem "$traefik_dir/dynamic/pebble-api-ca.pem"
  changed=$(python3 - "$traefik_dir/traefik.yml" <<'PY'
import re, sys
p = sys.argv[1]
raw = open(p).read()
new = re.sub(r'(?m)^      ca(Server|Certificates): .*\n', '', raw)
new = new.replace("      storage: /acme/acme.json\n", "      storage: /acme/acme.json\n"
                  '      caServer: "https://pebble:14000/dir"\n'
                  '      caCertificates: ["/etc/traefik/dynamic/pebble-api-ca.pem"]\n', 1)
if new != raw:
    open(p, "w").write(new)  # `sudo vps init` would render it back to Let's Encrypt
    print("yes")
PY
  )
  acme=$(podman volume inspect traefik-acme --format '{{.Mountpoint}}')/acme.json
else
  acme=$traefik_dir/acme.json
  changed=no
  podman cp pebble:/test/certs/pebble.minica.pem "$traefik_dir/acme-ca.pem.new"
  if cmp -s "$traefik_dir/acme-ca.pem.new" "$traefik_dir/acme-ca.pem"; then
    rm -f "$traefik_dir/acme-ca.pem.new"
  else
    mv "$traefik_dir/acme-ca.pem.new" "$traefik_dir/acme-ca.pem"
    changed=yes
  fi
  rm -f "$traefik_dir/pebble-api-ca.pem" # name used before M11
  # Before M11 this script edited traefik.yml itself and dropped dermaga's marker; dermaga renders it again.
  if [ -e "$traefik_dir/traefik.yml" ] && [ "$(head -1 "$traefik_dir/traefik.yml")" != "# managed by dermaga; static" ]; then
    rm -f "$traefik_dir/traefik.yml"
    changed=yes
    echo "traefik.yml without dermaga's marker removed: dermaga renders it with Pebble"
  fi
fi
dermaga=yes
systemctl --user cat dermaga.service >/dev/null 2>&1 || dermaga=no
if [ "$dermaga" = no ]; then
  echo "dermaga not installed yet: no drop-in to write"
else
want='[Service]
Environment=DERMAGA_DNS_RESOLVER=127.0.0.1:8053
Environment=DERMAGA_ACME_CA=https://pebble:14000/dir'
# Compared without comments: the installer writes the same settings with its own comment (DEC-44), in a
# folder that v0.11.0-rc.1 left to root, so an equal drop-in is never rewritten.
if [ "$(grep -v '^#' "$dropin" 2>/dev/null)" != "$want" ]; then
  mkdir -p "$dropin_dir"
  printf '%s\n' "$want" > "$dropin.new"
  mv "$dropin.new" "$dropin"
  changed=yes
fi
if [ "$changed" != yes ]; then
  echo "drop-in unchanged"
else
  systemctl --user daemon-reload
  # dermaga renders traefik.yml with Pebble and restarts Traefik when it changed (after pulling a new image)
  systemctl --user restart dermaga.service
  echo "drop-in written; dermaga restarted"
fi
fi
# A new Pebble container forgets every ACME account, and Traefik does not register again by itself
# (orders fail with accountDoesNotExist, M8a VM run). For each new Pebble container, drop Traefik's `le`
# account from acme.json (certificates stay) so the restart below registers a new one.
pebble_id=$(podman inspect pebble --format '{{.Id}}')
reset=no
if [ "$(cat "$state/pebble-account-for" 2>/dev/null)" != "$pebble_id" ]; then
  python3 - "$acme" <<'PY'
import json, os, sys
p = sys.argv[1]
if os.path.exists(p) and os.path.getsize(p) > 0:
    d = json.load(open(p))
    if d.get("le", {}).get("Account"):
        d["le"]["Account"] = None
        tmp = p + ".new"
        with open(os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
            json.dump(d, f, indent=2)
        os.replace(tmp, p)
PY
  echo "$pebble_id" > "$state/pebble-account-for"
  reset=yes
  echo "Traefik's ACME account dropped for the new Pebble (certificates kept)"
fi
if [ "$reset" = yes ] || { [ "$vps" = yes ] && [ "$changed" = yes ]; }; then
  systemctl --user restart traefik.service
  echo "traefik restarted (traefik.yml changed: $changed, account reset: $reset)"
else
  echo "Traefik points at Pebble; account current"
fi

systemctl --user is-active traefik.service
[ "$dermaga" = no ] || systemctl --user is-active dermaga.service
EOF

# Only after up: test_dns.sh recreates the state folder that down removed.
if [ "$ACTION" = up ]; then
  "$(dirname "$0")/test_dns.sh" "$VM_HOST" replay
fi
