#!/usr/bin/env bash
# M12 public panel checks against dermaga-vm (PNL-1, HOST-8, INST-13), run from the laptop.
# Needs test/vm/setup_pebble.sh up and `test/vm/test_dns.sh good DOMAIN`. The admin password is read
# from PASSWORD_FILE (one line, gitignored) and never printed.
#
#   test/vm/m12_panel_check.sh gate     [VM]                      panel.sock answers nothing (no admin password yet)
#   test/vm/m12_panel_check.sh password [VM] PASSWORD_FILE        set it through stdin; panel.sock now answers
#   test/vm/m12_panel_check.sh public   [VM] PASSWORD_FILE DOMAIN Settings -> Panel, then HTTPS from the laptop:
#                                                                  headers, spoofed client IP, login backoff, other Host
#                                                                  (FAILS=N failed logins, default 10)
#   test/vm/m12_panel_check.sh ban      [VM] PASSWORD_FILE DOMAIN HOST-8 with the real fail2ban: schedules the unban on
#                                                                  the VM first, fails logins until 80/443 refuse the
#                                                                  laptop, SSH still works, then waits for the unban.
#                                                                  sudo only for fail2ban-client (owner, 2026-12-15).
# Re-running is safe: `password` sets the same password again (sessions revoked), `public` saves the same domain.
set -Eeuo pipefail

cmd=${1:?gate|password|public}
shift
vm=dermaga-vm
if [[ $# -gt 0 && $1 != /* && $1 != tmp/* && $1 != *.* ]]; then vm=$1; shift; fi

echo "date: $(date -Is)"
echo "hostname: $(hostname)"
echo "commit: $(git rev-parse --short HEAD)"

failures=0
fail() { echo "FAIL  $1"; failures=$((failures + 1)); }
# check NAME CMD...: PASS when CMD succeeds.
check() {
  local name=$1
  shift
  if "$@"; then echo "PASS  $name"; else fail "$name"; fi
}
has() { grep -qi "$1" "$2"; }

# on_vm_sock ARGS...: curl on the VM against panel.sock; prints "exit=N status=S".
on_vm_sock() {
  # ssh joins its arguments into one command line, so the script and each argument are quoted for it.
  # shellcheck disable=SC2016 # expands on the VM
  local script='sock=/run/user/$(id -u)/dermaga/panel.sock
    code=0; status=$(curl -sS -o /dev/null -w "%{http_code}" --max-time 5 --unix-socket "$sock" "$@" 2>/tmp/m12-curl.err) || code=$?
    echo "exit=$code status=${status:-none} $(cat /tmp/m12-curl.err)"; rm -f /tmp/m12-curl.err'
  ssh "$vm" "bash -c $(printf '%q' "$script") bash $(printf '%q ' "$@")"
}

loopback_status() { ssh "$vm" 'curl -sS -o /dev/null -w "%{http_code}" --max-time 5 http://127.0.0.1:7070/api/health || true'; }

case $cmd in
gate)
  out=$(on_vm_sock -H "Host: panel.dermaga.test" http://panel/)
  echo "      panel.sock: $out"
  # curl 52 (empty reply) or 56 (reset): the connection is accepted and closed without a byte.
  check "panel.sock closes the connection without an answer" grep -Eq '^exit=(52|56) status=000' <<<"$out"
  # Negative control: the daemon itself is up, so the silence above is the gate, not a dead daemon.
  st=$(loopback_status)
  echo "      127.0.0.1:7070/api/health: $st"
  check "control: the daemon answers on loopback" test "$st" = 200
  ;;
password)
  pwfile=${1:?PASSWORD_FILE}
  ssh "$vm" '"$HOME"/.local/bin/dermaga admin set-password' <"$pwfile" | sed 's/^/      /'
  out=$(on_vm_sock -H "Host: other.example" http://panel/)
  echo "      panel.sock, Host other.example: $out"
  check "panel.sock answers once the password exists (404 for another Host)" grep -q "^exit=0 status=404" <<<"$out"
  ;;
public)
  pwfile=${1:?PASSWORD_FILE}
  domain=${2:?DOMAIN}
  work=$(mktemp -d)
  tunnel=
  cleanup() { [[ -n $tunnel ]] && kill "$tunnel" 2>/dev/null; rm -rf "$work"; }
  trap cleanup EXIT
  jq -n --rawfile p "$pwfile" '{password: ($p | rtrimstr("\n"))}' >"$work/login.json"
  jq -n '{password: "wrong-password-m12"}' >"$work/wrong.json"
  ip=$(ssh "$vm" "ip -4 -o addr show scope global | awk '{print \$4}' | cut -d/ -f1 | head -n1")
  scp -q "$vm:.local/share/dermaga/traefik/pebble-minica.pem" "$work/ca.pem"
  since=$(ssh "$vm" 'date "+%Y-%m-%d %H:%M:%S"')

  # 1. Settings -> Panel through the operator tunnel (loopback), as the browser would send it.
  ssh -N -L 17070:127.0.0.1:7070 "$vm" &
  tunnel=$!
  for _ in $(seq 50); do curl -s -o /dev/null http://127.0.0.1:17070/api/health && break; sleep 0.2; done
  lo=(-sS --max-time 120 -b "$work/jar" -c "$work/jar" -H "Origin: http://127.0.0.1:17070" -H "Content-Type: application/json")
  st=$(curl "${lo[@]}" -o /dev/null -w "%{http_code}" --data @"$work/login.json" http://127.0.0.1:17070/api/auth/login || true)
  check "login on loopback (status $st)" test "$st" = 200
  st=$(curl "${lo[@]}" -o "$work/put.json" -w "%{http_code}" -X PUT --data "{\"domain\":\"$domain\"}" http://127.0.0.1:17070/api/settings/panel || true)
  echo "      PUT /api/settings/panel: $st $(jq -c '{panel_domain, error, certificate: .certificate.status?}' "$work/put.json" 2>/dev/null || cat "$work/put.json")"
  check "Settings -> Panel saves $domain" test "$st" = 200

  # 2. HTTPS from the laptop, through Traefik, with Pebble's certificate.
  https=(-sS --max-time 10 --resolve "$domain:443:$ip" --cacert "$work/ca.pem")
  for _ in $(seq 60); do curl "${https[@]}" -o /dev/null "https://$domain/api/health" 2>/dev/null && break; sleep 2; done
  curl "${https[@]}" -D "$work/h" -o /dev/null "https://$domain/" || true
  tr -d '\r' <"$work/h" | grep -iE '^(HTTP/|content-security-policy|strict-transport-security)' | sed 's/^/      /'
  check "https://$domain/ answers 200 with a trusted certificate" has '^HTTP/[0-9.]* 200' "$work/h"
  check "CSP on the panel domain" has '^content-security-policy:' "$work/h"
  check "HSTS on the panel domain" has '^strict-transport-security:' "$work/h"

  # 3. Another Host on the same IP and certificate: Traefik routes nothing there.
  st=$(curl "${https[@]}" -o /dev/null -w "%{http_code}" -H "Host: other.$domain" "https://$domain/" || true)
  echo "      Host other.$domain: $st"
  check "another Host gets 404" test "$st" = 404

  # 4. Ten failed logins with spoofed client headers, waiting out the backoff (429 + Retry-After).
  pub=("${https[@]}" -H "Origin: https://$domain" -H "Content-Type: application/json"
    -H "X-Real-Ip: 203.0.113.9" -H "X-Forwarded-For: 203.0.113.9")
  failed=0 limited=0
  fails=${FAILS:-10}
  while ((failed < fails)); do
    st=$(curl "${pub[@]}" -D "$work/lh" -o /dev/null -w "%{http_code}" --data @"$work/wrong.json" "https://$domain/api/auth/login" || true)
    case $st in
    401) failed=$((failed + 1)) ;;
    429) limited=$((limited + 1)); sleep "$(tr -d '\r' <"$work/lh" | awk 'tolower($1)=="retry-after:" {print $2}')" ;;
    *) fail "failed login answers 401 or 429 (got $st)"; break ;;
    esac
  done
  st=$(curl "${pub[@]}" -o /dev/null -w "%{http_code}" --data @"$work/wrong.json" "https://$domain/api/auth/login" || true)
  echo "      $fails failed logins (with $limited waits on 429), then at once: $st"
  check "login backoff answers 429 right after a failure" test "$st" = 429

  # 5. The journal names the real peer, never the spoofed header.
  lines=$(ssh "$vm" "journalctl --user -u dermaga --since '$since' -o cat | grep '^dermaga: panel login failed from '" || true)
  printf '%s\n' "$lines" | sort | uniq -c | sed 's/^/      /'
  n=$(printf '%s\n' "$lines" | grep -c . || true)
  check "at least $fails 'panel login failed' lines in the journal (got $n)" test "$n" -ge "$fails"
  check "spoofed X-Real-Ip/X-Forwarded-For ignored" test "${lines//203.0.113.9/}" = "$lines"

  # Negative control: straight to panel.sock (no Traefik), X-Real-Ip is what the log shows, so the
  # check above would catch a Traefik that passed the client's header through.
  since2=$(ssh "$vm" 'date "+%Y-%m-%d %H:%M:%S"')
  on_vm_sock -H "Host: $domain" -H "Origin: https://$domain" -H "Content-Type: application/json" \
    -H "X-Real-Ip: 198.51.100.7" --data '{"password":"wrong-password-m12"}' http://panel/api/auth/login >/dev/null
  ctl=$(ssh "$vm" "journalctl --user -u dermaga --since '$since2' -o cat | grep '^dermaga: panel login failed from ' || true")
  echo "      control: $ctl"
  check "control: without Traefik the header reaches the log" test "${ctl//198.51.100.7/}" != "$ctl"

  # Leave no backoff behind: one correct login from the laptop clears it.
  for _ in $(seq 35); do
    st=$(curl "${https[@]}" -H "Origin: https://$domain" -H "Content-Type: application/json" -c "$work/pjar" \
      -o /dev/null -w "%{http_code}" --data @"$work/login.json" "https://$domain/api/auth/login" || true)
    [[ $st == 429 ]] || break
    sleep 1
  done
  check "correct login on https://$domain answers 200 (got $st)" test "$st" = 200
  check "it sets __Host-dermaga_session" has '__Host-dermaga_session' "$work/pjar"
  ;;
ban)
  pwfile=${1:?PASSWORD_FILE}
  domain=${2:?DOMAIN}
  unban_after=${UNBAN_AFTER:-480}
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  jq -n '{password: "wrong-password-m12"}' >"$work/wrong.json"
  ip=$(ssh "$vm" "ip -4 -o addr show scope global | awk '{print \$4}' | cut -d/ -f1 | head -n1")
  me=$(ssh "$vm" 'echo "${SSH_CLIENT%% *}"')
  scp -q "$vm:.local/share/dermaga/traefik/pebble-minica.pem" "$work/ca.pem"
  https=(-sS --max-time 5 --resolve "$domain:443:$ip" --cacert "$work/ca.pem")
  f2b() { ssh "$vm" "sudo -S -p '' fail2ban-client status $1" <"$pwfile" | grep -E 'Currently banned|Banned IP list' || echo "(status of $1 not readable)"; }
  # The way back first, on the VM itself, in case the laptop loses more than 80/443.
  # a background job's stdin is /dev/null, so sudo reads the password from a 0600 file, removed after
  ssh "$vm" "umask 077; pw=\$(mktemp); cat >\$pw; nohup bash -c 'sleep $unban_after; sudo -S -p \"\" fail2ban-client set dermaga-panel unbanip $me <\$0; rm -f \$0' \$pw >/tmp/m12-unban.log 2>&1 &" <"$pwfile"
  echo "      unban of $me scheduled on the VM in ${unban_after}s"
  st=$(curl "${https[@]}" -o /dev/null -w "%{http_code}" "https://$domain/api/health" || true)
  check "control: https://$domain answers before the failures ($st)" test "$st" = 200
  f2b dermaga-panel | sed 's/^/      before: /'
  pub=("${https[@]}" -H "Origin: https://$domain" -H "Content-Type: application/json")
  failed=0 banned=no
  for _ in $(seq 40); do
    st=$(curl "${pub[@]}" -D "$work/lh" -o /dev/null -w "%{http_code}" --data @"$work/wrong.json" "https://$domain/api/auth/login" 2>/dev/null || true)
    case $st in
    401) failed=$((failed + 1)) ;;
    429) sleep "$(tr -d '\r' <"$work/lh" | awk 'tolower($1)=="retry-after:" {print $2}')" ;;
    000) banned=yes; break ;;
    esac
    ((failed < 10)) || sleep 2
  done
  echo "      $failed failed logins in this run; https refused: $banned"
  check "the laptop is banned from 443 after the failures" test "$banned" = yes
  check "port 80 refused too" bash -c "! curl -sS --max-time 5 -o /dev/null http://$ip/ 2>/dev/null"
  check "SSH still works while banned" ssh "$vm" true
  f2b dermaga-panel | sed 's/^/      during: /'
  f2b recidive | sed 's/^/      recidive: /'
  check "fail2ban lists $me in dermaga-panel" bash -c "ssh $vm \"sudo -S -p '' fail2ban-client status dermaga-panel\" <'$pwfile' | grep -q '$me'"
  for _ in $(seq $((unban_after / 5 + 24))); do
    curl "${https[@]}" -o /dev/null "https://$domain/api/health" 2>/dev/null && break
    sleep 5
  done
  st=$(curl "${https[@]}" -o /dev/null -w "%{http_code}" "https://$domain/api/health" || true)
  ssh "$vm" 'cat /tmp/m12-unban.log; rm -f /tmp/m12-unban.log' | sed 's/^/      unban: /'
  check "after the scheduled unban https answers again ($st)" test "$st" = 200
  f2b dermaga-panel | sed 's/^/      after: /'
  ;;
*)
  echo "usage: $0 gate|password|public|ban [VM] ..." >&2
  exit 2
  ;;
esac

if ((failures > 0)); then
  echo "RESULT: FAIL ($failures)"
  exit 1
fi
echo "RESULT: PASS"
