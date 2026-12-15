#!/usr/bin/env bash
# HOST-8 on dermaga-vm without root, for this tree's install/install.sh against the installed config:
#  1. jail parsing: fail2ban-client -d must start dermaga-panel with backend systemd[journalflags=1];
#  2. panel filter on the real journal: fail2ban-regex must match the failed panel logins;
#  3. recidive filter on a sample log: an sshd ban counts, a dermaga-panel ban does not.
# The installed copy (/etc/fail2ban) is the control for 1 and 2, the stock recidive for 3.
# Works in a temporary directory on the VM, removed after; changes nothing.
#   test/vm/f2b_check.sh [VM]
set -Eeuo pipefail
vm=${1:-dermaga-vm}
echo "date: $(date -Is)"
echo "hostname: $(hostname)"
echo "commit: $(git rev-parse --short HEAD)"
heredoc() { sed -n "/$1 0644 <<'\\?EOF'\\?\$/,/^EOF\$/p" install/install.sh | sed '1d;$d'; }
recidive=$(heredoc 'filter.d\/dermaga-recidive.conf"')
panel=$(heredoc 'filter.d\/dermaga-panel.conf"')
# shellcheck disable=SC2016 # a literal $F2B_JAIL in the pattern
jail=$(heredoc '"\$F2B_JAIL"')
for v in recidive panel jail; do [[ -n ${!v} ]] || { echo "FAIL: $v not found in install/install.sh"; exit 1; }; done
b() { base64 -w0 <<<"$1"; }
ssh "$vm" bash -s -- "$(b "$recidive")" "$(b "$panel")" "$(b "$jail")" <<'REMOTE'
set -Eeuo pipefail
d=$(mktemp -d); trap 'rm -rf "$d"' EXIT
uid=$(id -u server)
cp -r /etc/fail2ban "$d/new"
cp -r /etc/fail2ban "$d/old"
base64 -d <<<"$1" >"$d/new/filter.d/dermaga-recidive.conf"
base64 -d <<<"$2" >"$d/new/filter.d/dermaga-panel.conf"
base64 -d <<<"$3" | sed "s/\$ports/4222/; s/\$uid/$uid/" >"$d/new/jail.d/90-dermaga.local"
fail2ban-client --version | head -1
fail=0
check() { if eval "$2"; then echo "PASS: $1"; else echo "FAIL: $1"; fail=1; fi; }

echo "== 1. jail parsing"
for c in old new; do
  printf -v "a_$c" '%s' "$(fail2ban-client -c "$d/$c" -d 2>/dev/null | grep -F "['add', 'dermaga-panel'," || true)"
done
echo "old: $a_old"
echo "new: $a_new"
check "installed (rc.1) config starts dermaga-panel without journalflags (control)" '[[ -n $a_old && $a_old != *journalflags* ]]'
check "this tree starts dermaga-panel with systemd[journalflags=1]" '[[ $a_new == *"systemd[journalflags=1]"* ]]'

echo "== 2. panel filter on the journal (failed panel logins of server, uid $uid)"
for c in old new; do
  printf '\n[Init]\njournalmatch = _SYSTEMD_USER_UNIT=dermaga.service _UID=%s\n' "$uid" >>"$d/$c/filter.d/dermaga-panel.conf"
  out=$(fail2ban-regex "systemd-journal[journalflags=1]" "$d/$c/filter.d/dermaga-panel.conf" 2>&1 || true)
  lines=$(grep -m1 '^Lines:' <<<"$out" || echo "Lines: none")
  echo "$c: $lines"
  printf -v "m_$c" '%s' "$(sed -nE 's/^Lines: [0-9]+ lines, [0-9]+ ignored, ([0-9]+) matched.*/\1/p' <<<"$lines")"
done
check "installed (rc.1) filter matches no journal line (control)" '[[ ${m_old:-0} == 0 ]]'
check "this tree's filter matches the failed panel logins" '[[ ${m_new:-0} -gt 0 ]]'

echo "== 3. recidive filter on a sample log"
cat >"$d/sample.log" <<'L'
2026-12-15 10:00:01,100 fail2ban.actions        [811]: NOTICE  [sshd] Ban 203.0.113.5
2026-12-15 10:00:02,200 fail2ban.actions        [811]: NOTICE  [dermaga-panel] Ban 203.0.113.6
L
for f in recidive dermaga-recidive; do
  out=$(fail2ban-regex --print-all-matched "$d/sample.log" "$d/new/filter.d/$f.conf" 2>&1)
  hits=$(sed -n '/Matched line/,/^`-/p' <<<"$out" | grep -oE '203\.0\.113\.[56]' | sort -u | tr '\n' ' ')
  echo "$f: $(grep -m1 '^Lines:' <<<"$out") hosts: $hits"
  printf -v "h_${f//-/_}" '%s' "$hits"
done
check "stock recidive counts the panel ban (control)" '[[ $h_recidive == *203.0.113.6* ]]'
check "dermaga-recidive counts the sshd ban" '[[ $h_dermaga_recidive == *203.0.113.5* ]]'
check "dermaga-recidive ignores the panel ban" '[[ $h_dermaga_recidive != *203.0.113.6* ]]'
exit $fail
REMOTE
