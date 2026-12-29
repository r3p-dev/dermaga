#!/usr/bin/env bash
# Proves on dermaga-vm that parts of two projects cannot reach each other (NET-1), and that only
# isolate=strict does that: with a normal network, and with isolate=true, a check below fails.
# It uses networks and containers of its own (nettest-*) and removes them; nothing of dermaga changes.
set -Eeuo pipefail

HOST="$(ssh dermaga-vm hostname)"
[[ "$HOST" == "dermaga-vm" ]] || { echo "ERROR: this is $HOST, not dermaga-vm" >&2; exit 1; }
echo "Host: $HOST  $(ssh dermaga-vm podman --version)  $(date -Is)"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# The option comes from the unit that dermaga writes, so the test follows the code.
OPTION="$(sed -n 's/^Options=//p' "$SCRIPT_DIR/../../internal/quadlet/testdata/project-network-unit.golden")"
echo "dermaga writes: Options=${OPTION:-<none>}"

ssh dermaga-vm "OPTION='$OPTION' bash -s" <<'REMOTE'
set -Eeuo pipefail
IMAGE="docker.io/alpine/socat:1.8.1.3@sha256:71131702f671a88b3808a70b7330f9679cd9b9933adcafadc191508edfe55bba"
podman image exists "$IMAGE" || podman pull -q "$IMAGE" >/dev/null

cleanup() {
  podman rm -f -t 0 nettest-db nettest-app nettest-other nettest-web >/dev/null 2>&1 || true
  podman network rm nettest-one nettest-two nettest-shared >/dev/null 2>&1 || true
}
trap cleanup EXIT

run() { podman run -d --pull=never --name "$1" --network "$2" --entrypoint "$3" "$IMAGE" "${@:4}" >/dev/null; }

# reaches FROM: "open" or "closed", asked by address, so DNS plays no part.
reaches() {
  if podman exec "$1" nc -z -w 2 "$DB" 5432 >/dev/null 2>&1; then echo open; else echo closed; fi
}

# check OPTION: prints the three answers of a network with this option.
check() {
  cleanup
  local opt=()
  [[ -z "$1" ]] || opt=(--opt "$1")
  podman network create "${opt[@]}" nettest-one >/dev/null
  podman network create "${opt[@]}" nettest-two >/dev/null
  podman network create nettest-shared >/dev/null # like web: never isolated
  run nettest-db nettest-one nc -lk -p 5432 -e true
  run nettest-app nettest-one sleep 300
  run nettest-other nettest-two sleep 300
  run nettest-web nettest-shared sleep 300
  DB="$(podman inspect -f '{{(index .NetworkSettings.Networks "nettest-one").IPAddress}}' nettest-db)"
  echo "same project $(reaches nettest-app), other project $(reaches nettest-other), from web $(reaches nettest-web)"
}

want="same project open, other project closed, from web closed"
failed=0
got="$(check "$OPTION")"
echo "as dermaga writes it: $got"
[[ "$got" == "$want" ]] || { echo "FAIL: want $want"; failed=1; }

# The control: without strict the same test must fail, otherwise it proves nothing.
for option in "" "isolate=true"; do
  got="$(check "$option")"
  echo "control ${option:-normal network}: $got"
  [[ "$got" != "$want" ]] || { echo "FAIL: this control also passes, so the test proves nothing"; failed=1; }
  [[ "$got" == "same project open,"* ]] || { echo "FAIL: the control could not reach its own project"; failed=1; }
done
exit "$failed"
REMOTE
echo "PASS: only ${OPTION} keeps projects apart"
