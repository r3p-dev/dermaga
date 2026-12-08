#!/usr/bin/env bash
# test/vm/rel_harness.sh - Orchestrate REL-1..REL-10 checks on dermaga-vm.
# Usage: test/vm/rel_harness.sh [VM_HOST] [VM_IP] [SSH_PORT] [SSH_KEY]
set -euo pipefail

VM_HOST="${1:-${VM_HOST:-dermaga-vm}}"
VM_IP="${2:-192.168.122.217}"
SSH_PORT="${3:-4222}"
SSH_KEY="${4:-$HOME/.ssh/dermaga-vm}"

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_DIR"

echo "=== Dermaga REL-1..REL-10 Harness ==="
echo "Timestamp: $(date -Is)"
echo "Host:      $(hostname)"
echo "Commit:    $(git rev-parse --short HEAD)"

echo "--- 1. Hardening & firewall state (REL-1..REL-3) ---"
test/vm/m3_check.sh state "$VM_IP" "$SSH_PORT" "$SSH_KEY"
test/vm/m3_check.sh running "$VM_IP" "$SSH_PORT" "$SSH_KEY"
test/vm/m3_check.sh control "$VM_IP" "$SSH_PORT" "$SSH_KEY"
test/vm/port_scan.sh --once "$VM_IP" "$SSH_PORT,80,443"

echo "--- 2. Pebble & DNS setup (REL-7) ---"
test/vm/setup_pebble.sh "$VM_HOST" up

echo "--- 3. NFR-2 memory measurement (REL-9) ---"
test/vm/measure_nfr2.sh "$VM_HOST"

echo "--- 4. Seed & M7/M8 invariants ---"
test/vm/seed.sh

echo "--- 5. Denied logins last (REL-2) ---"
test/vm/m3_check.sh access "$VM_IP" "$SSH_PORT" "$SSH_KEY"

echo "PASS: REL harness completed"
