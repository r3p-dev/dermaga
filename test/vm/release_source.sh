#!/usr/bin/env bash
# Test release source on dermaga-vm for the panel's update (DEC-48). Idempotent; `down` leaves nothing.
#
#   test/vm/release_source.sh [VM_HOST] up                            serve 127.0.0.1:8089 on the VM and point
#                                                                     dermaga at it (drop-in, restarts dermaga)
#   test/vm/release_source.sh [VM_HOST] publish TAG BINARY [tamper]   the release list becomes this one release
#                                                                     (pre-release); `tamper` writes a wrong
#                                                                     SHA-256 into its checksums.txt
#   test/vm/release_source.sh [VM_HOST] hits                          GET /releases requests served since `up`
#   test/vm/release_source.sh [VM_HOST] down                          stop it, remove the drop-in and the files,
#                                                                     restart dermaga
#
# The source has the shape of GitHub's REST API (`GET /releases` with `browser_download_url` assets),
# served by `python3 -m http.server` in the transient user unit dermaga-test-releases.service, whose
# journal is the request log. dermaga accepts plain http only to this machine (ValidateReleasesURL).
set -Eeuo pipefail

VM_HOST=dermaga-vm
case ${1:-} in up | publish | hits | down | "") ;; *)
  VM_HOST=$1
  shift
  ;;
esac
cmd=${1:-}
echo "date: $(date -Is)"
echo "hostname: $(hostname)"
echo "commit: $(git rev-parse --short HEAD 2>/dev/null || echo none)"

case $cmd in
up | hits | down) ;;
publish)
  tag=${2:-}
  bin=${3:-}
  tamper=${4:-}
  [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ && -f $bin && ($tamper == "" || $tamper == tamper) ]] || {
    echo "usage: $0 [VM_HOST] publish TAG BINARY [tamper]" >&2
    exit 2
  }
  scp -q "$bin" "$VM_HOST:.cache/dermaga-test-release.bin"
  ;;
*)
  echo "usage: $0 [VM_HOST] up | publish TAG BINARY [tamper] | hits | down" >&2
  exit 2
  ;;
esac

ssh "$VM_HOST" bash -s -- "$cmd" "${tag:-}" "${tamper:-}" <<'EOF'
set -Eeuo pipefail
cmd=$1 tag=${2:-} tamper=${3:-}
root=$HOME/.local/share/dermaga-test/releases
unit=dermaga-test-releases.service
dropin=$HOME/.config/systemd/user/dermaga.service.d/91-test-releases.conf
want=$'[Service]\nEnvironment=DERMAGA_RELEASES_URL=http://127.0.0.1:8089/releases'
case $cmd in
up)
  mkdir -p "$root"
  [[ -f $root/releases ]] || echo '[]' >"$root/releases"
  if ! systemctl --user is-active --quiet "$unit"; then
    systemctl --user reset-failed "$unit" 2>/dev/null || true
    systemd-run --user --unit="$unit" --quiet /usr/bin/python3 -m http.server 8089 --bind 127.0.0.1 --directory "$root"
    echo "started $unit on 127.0.0.1:8089"
  else
    echo "$unit already running"
  fi
  journalctl --user -u "$unit" -n 0 --show-cursor -o cat 2>/dev/null | sed -n 's/^-- cursor: //p' >"$root/.cursor"
  if [[ ! -f $dropin || $(cat "$dropin") != "$want" ]]; then
    mkdir -p "$(dirname "$dropin")"
    printf '%s\n' "$want" >"$dropin"
    systemctl --user daemon-reload
    systemctl --user restart dermaga.service
    echo "drop-in written, dermaga restarted"
  else
    echo "drop-in already in place"
  fi
  ;;
publish)
  mkdir -p "$root/$tag"
  mv -f "$HOME/.cache/dermaga-test-release.bin" "$root/$tag/dermaga-linux-amd64"
  sum=$(sha256sum "$root/$tag/dermaga-linux-amd64" | awk '{print $1}')
  if [[ $tamper == tamper ]]; then
    sum=$(printf 'tampered %s' "$tag" | sha256sum | awk '{print $1}')
  fi
  printf '%s  dermaga-linux-amd64\n' "$sum" >"$root/$tag/checksums.txt"
  python3 -I - "$root" "$tag" <<'PY'
import json, sys
root, tag = sys.argv[1:3]
base = "http://127.0.0.1:8089/" + tag + "/"
rel = {"tag_name": tag, "draft": False, "prerelease": "-" in tag, "html_url": base,
       "published_at": "2026-12-02T12:00:00Z",
       "body": "### Test\n- Release from test/vm/release_source.sh, not a real release.\n\n### Upgrade\n- Test release: nothing in Traefik changes.",
       "assets": [{"name": "dermaga-linux-amd64", "browser_download_url": base + "dermaga-linux-amd64"},
                  {"name": "checksums.txt", "browser_download_url": base + "checksums.txt"}]}
json.dump([rel], open(root + "/releases", "w"))
PY
  echo "published $tag (binary sha256 $(sha256sum "$root/$tag/dermaga-linux-amd64" | awk '{print $1}'), checksums.txt says $sum)"
  ;;
hits)
  cursor=$(cat "$root/.cursor" 2>/dev/null || true)
  n=$(journalctl --user -u "$unit" ${cursor:+--after-cursor="$cursor"} -o cat 2>/dev/null | grep -c '"GET /releases' || true)
  echo "GET /releases since up: $n"
  ;;
down)
  if systemctl --user is-active --quiet "$unit"; then systemctl --user stop "$unit"; fi
  systemctl --user reset-failed "$unit" 2>/dev/null || true
  if [[ -f $dropin ]]; then
    rm -f "$dropin"
    rmdir --ignore-fail-on-non-empty "$(dirname "$dropin")"
    systemctl --user daemon-reload
    systemctl --user restart dermaga.service
    echo "drop-in removed, dermaga restarted"
  fi
  rm -rf "$HOME/.local/share/dermaga-test" "$HOME/.cache/dermaga-test-release.bin"
  echo "release source down; left: $(ls -d "$HOME"/.local/share/dermaga-test "$dropin" 2>/dev/null | wc -l) files"
  ;;
esac
EOF
