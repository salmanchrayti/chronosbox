#!/usr/bin/env bash
set -u

pass=0
unavailable=0

report() {
  local name="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    printf 'AVAILABLE: %s\n' "$name"
    pass=$((pass + 1))
  else
    printf 'UNAVAILABLE: %s\n' "$name"
    unavailable=$((unavailable + 1))
  fi
}

printf 'Linux isolation capability probe\n'
printf 'Kernel: %s\n' "$(uname -sr)"
printf 'Architecture: %s\n' "$(uname -m)"
printf 'Identity: uid=%s euid=%s\n' "$(id -u)" "$(id -u)"

if ! command -v unshare >/dev/null 2>&1; then
  printf 'UNAVAILABLE: util-linux unshare command is not installed\n'
  printf 'Summary: 0 available, 3 unavailable\n'
  exit 0
fi

report "unprivileged user namespace" unshare --user --map-root-user -- true
report "user + mount namespaces" unshare --user --map-root-user --mount -- true
report "user + mount + PID namespaces" unshare --user --map-root-user --mount --pid --fork -- true

printf 'Summary: %s available, %s unavailable\n' "$pass" "$unavailable"
printf 'NOTE: capability availability is not proof of filesystem, network, credential, or process isolation.\n'
