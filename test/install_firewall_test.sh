#!/usr/bin/env bash
# test/install_firewall_test.sh - Unit tests for install.sh apply_firewall and systemctl retry.
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

export DERMAGA_TEST_ROOT="$TMP_DIR/root"
mkdir -p "$DERMAGA_TEST_ROOT/etc"

# shellcheck source=install/install.sh
source "$REPO_DIR/install/install.sh"

# Stubs shared across test cases.
sleep() { :; }
nft() { return 0; }
ok() { :; }

run_case() {
  local mode=$1
  local calls_file="$TMP_DIR/calls-$mode.log"
  local state_count_file="$TMP_DIR/state-count-$mode"
  local applied_file="$TMP_DIR/applied-$mode"
  : > "$calls_file"
  printf '0' > "$state_count_file"

  rm -f "$NFT_CONF" "$applied_file"
  WROTE_CHANGED=0
  CHANGES=0

  live_firewall_ok() { [[ -e $applied_file ]]; }

  systemctl() {
    printf '%s\n' "$*" >> "$calls_file"
    if [[ ${1:-} == start || ${1:-} == reload ]]; then
      : > "$applied_file"
      return 0
    fi
    if [[ ${1:-} == show && ${2:-} == -p && ${3:-} == ActiveState ]]; then
      local n
      n=$(cat "$state_count_file")
      n=$((n + 1))
      printf '%s' "$n" > "$state_count_file"
      if [[ $mode == transient_active ]]; then
        if ((n == 1)); then
          echo "Failed to retrieve unit state: Connection reset by peer" >&2
          return 1
        fi
        echo "active"
        return 0
      elif [[ $mode == genuinely_inactive ]]; then
        echo "inactive"
        return 0
      fi
    fi
    return 0
  }

  apply_firewall 4222

  if grep -q '^restart ' "$calls_file"; then
    echo "FAIL ($mode): systemctl restart must never run" >&2
    cat "$calls_file" >&2
    exit 1
  fi

  if [[ $mode == transient_active ]]; then
    grep -q '^reload nftables.service$' "$calls_file" || {
      echo "FAIL ($mode): expected systemctl reload nftables.service" >&2
      cat "$calls_file" >&2
      exit 1
    }
    if grep -q '^start ' "$calls_file"; then
      echo "FAIL ($mode): systemctl start must not run for active unit" >&2
      cat "$calls_file" >&2
      exit 1
    fi
  elif [[ $mode == genuinely_inactive ]]; then
    grep -q '^start nftables.service$' "$calls_file" || {
      echo "FAIL ($mode): expected systemctl start nftables.service" >&2
      cat "$calls_file" >&2
      exit 1
    }
    if grep -q '^reload ' "$calls_file"; then
      echo "FAIL ($mode): systemctl reload must not run for inactive unit" >&2
      cat "$calls_file" >&2
      exit 1
    fi
  fi
}

run_case transient_active
run_case genuinely_inactive
echo "PASS: install_firewall_test (transient_active -> reload, genuinely_inactive -> start, never restart)"
