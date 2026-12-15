#!/usr/bin/env bash
# Prints what an install would change, readable without root: users, listening ports, packages and
# the mtimes of the files the installer writes. Compare two runs to prove "no change" (INST-13).
#   test/vm/host_fingerprint.sh SSH_TARGET
set -Eeuo pipefail
target=${1:?ssh target}
echo "date: $(date -Is)"
echo "hostname: $(hostname)"
echo "commit: $(git rev-parse --short HEAD)"
ssh "$target" 'id server 2>&1 | sed "s/(.*//"
ss -Htln | awk "{print \$4}" | sort -u | tr "\n" " "; echo
dpkg-query -W -f "\${Package} \${Status}\n" fail2ban nftables podman 2>&1 | sort
for f in /etc/ssh/sshd_config /etc/ssh/sshd_config.d /etc/nftables.conf /etc/fail2ban /etc/sudoers.d /etc/sysctl.d /home; do
  stat -c "%n %Y" "$f" 2>/dev/null || echo "$f missing"
done'
