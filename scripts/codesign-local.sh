#!/usr/bin/env bash
# codesign-local.sh <binary> <identifier>
#
# Give a launchd-run binary a stable code identity so macOS TCC grants (e.g.
# removable-volume access to /Volumes/Scratch) survive rebuilds (T-12226). An
# ad-hoc linker signature changes with every build, so TCC treats each build as
# a new app. Signing with the node's shared self-signed identity and a fixed
# identifier makes the designated requirement `identifier X and certificate
# leaf = H"…"`, which stays the same from build to build.
#
# The identity is the per-node `Praesidium Local Code Signing` cert from
# hrc-runtime T-12224 (var/agents/references/macos-code-signing.md);
# PRAESIDIUM_CODESIGN_IDENTITY overrides the name. A node without the identity
# keeps the linker's ad-hoc signature. That is a config fallback, not an error.
set -euo pipefail

binary="$1"
identifier="$2"
identity="${PRAESIDIUM_CODESIGN_IDENTITY:-Praesidium Local Code Signing}"

[[ "$(uname -s)" == "Darwin" ]] || exit 0

# Sign the way var/agents/references/macos-code-signing.md prescribes: unlock
# the dedicated praesidium-codesign keychain from its password file, then sign
# by the certificate's SHA-1 restricted to that keychain. Signing by name
# without the unlock fails over ssh ("User interaction is not allowed") and
# raises an unlock dialog on a GUI console, which hangs an unattended install.
kc="${PRAESIDIUM_CODESIGN_KEYCHAIN:-$HOME/Library/Keychains/praesidium-codesign.keychain-db}"
pwfile="${PRAESIDIUM_CODESIGN_KEYCHAIN_PASSWORD_FILE:-$HOME/praesidium/var/codesign/praesidium-codesign.keychain.password}"
if [[ ! -f "$kc" || ! -r "$pwfile" ]]; then
  echo "  codesign: no praesidium-codesign keychain on this node; $(basename "$binary") stays ad-hoc signed"
  exit 0
fi
if ! security unlock-keychain -p "$(<"$pwfile")" "$kc" 2>&1; then
  echo "  ✗ codesign: could not unlock $kc; TCC grants will not survive this build" >&2
  exit 1
fi
# No -v: a self-signed identity is not "valid" (untrusted root) but codesign
# signs with it all the same.
hash="$(security find-identity -p codesigning "$kc" 2>/dev/null |
  awk -v q="\"$identity\"" 'index($0, q) && $1 ~ /^[0-9]+\)$/ { print $2; exit }')"
if [[ -z "$hash" ]]; then
  echo "  codesign: no \"$identity\" identity in $kc; $(basename "$binary") stays ad-hoc signed"
  exit 0
fi

if ! codesign -f -s "$hash" --keychain "$kc" -i "$identifier" --timestamp=none "$binary" 2>&1; then
  echo "  ✗ codesign: signing $binary with \"$identity\" failed; TCC grants will not survive this build" >&2
  exit 1
fi
echo "✓ Signed $(basename "$binary") as $identifier ($(codesign -dr - "$binary" 2>&1 | sed -n 's/^designated => //p'))"
