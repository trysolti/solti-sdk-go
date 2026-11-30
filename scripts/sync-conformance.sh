#!/usr/bin/env bash
# Syncs the canonical cross-SDK conformance fixtures from the
# trysolti/sdk-conformance repo into testdata/conformance.
#
# Usage:
#   scripts/sync-conformance.sh [path-to-sdk-conformance]
# Without an argument, a sibling checkout (../sdk-conformance) is used.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
source="${1:-$here/../sdk-conformance}"

if [ ! -d "$source/fixtures" ]; then
  echo "error: $source/fixtures not found; pass the sdk-conformance checkout path" >&2
  exit 1
fi

mkdir -p "$here/testdata/conformance"
rm -rf "$here"/testdata/conformance/*
cp -R "$source/fixtures/." "$here/testdata/conformance/"
echo "synced $(find "$here/testdata/conformance" -name '*.json' | wc -l | tr -d ' ') fixtures from $source"
