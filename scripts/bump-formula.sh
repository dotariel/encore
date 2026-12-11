#!/usr/bin/env bash
# Points Formula/encore.rb at a release tag: its tag and the commit it names.
# Usage: scripts/bump-formula.sh v0.2.0
set -euo pipefail

version="$1"
root="$(cd "$(dirname "$0")/.." && pwd)"
revision="$(git -C "$root" rev-parse "$version^{commit}")"
sed -i.bak -E \
  -e "s|^( +tag: +)\"[^\"]+\"|\1\"$version\"|" \
  -e "s|^( +revision: +)\"[^\"]+\"|\1\"$revision\"|" \
  "$root/Formula/encore.rb"
rm "$root/Formula/encore.rb.bak"
grep -E 'tag:|revision:' "$root/Formula/encore.rb"
