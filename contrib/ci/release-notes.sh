#!/usr/bin/env bash

# Print the entry of a version in CHANGELOG.md.
#
# Usage: release-notes.sh <version>

set -euo pipefail

version="${1:?version is required}"

awk -v heading="## [${version}]" '
  /^## \[/ { if (found) exit; found = index($0, heading) == 1 }
  found
' "$(dirname "$0")/../../CHANGELOG.md"
