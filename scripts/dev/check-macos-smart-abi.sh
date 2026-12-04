#!/usr/bin/env bash
set -euo pipefail

if [[ "$(uname -s)" != "Darwin" ]]; then
  printf 'Este probe requiere un runner macOS nativo.\n' >&2
  exit 2
fi

sdk_root="$(xcrun --sdk macosx --show-sdk-path)"
compiler="$(xcrun --sdk macosx --find clang)"
probe_source="scripts/dev/macos-smart-abi-probe.c"
probe_binary="$(mktemp "${TMPDIR:-/tmp}/soptraz-macos-smart-abi.XXXXXX")"
trap 'rm -f "$probe_binary"' EXIT

if [[ ! -f "$probe_source" ]]; then
  printf 'No se encontró el probe del SDK: %s\n' "$probe_source" >&2
  exit 2
fi

printf 'SDK macOS: %s\n' "$sdk_root"
printf 'Compilador: %s\n' "$compiler"

"$compiler" \
  -std=c11 \
  -Wall -Wextra -Werror \
  -isysroot "$sdk_root" \
  "$probe_source" \
  -o "$probe_binary"

"$probe_binary"
