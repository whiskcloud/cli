#!/usr/bin/env bash
set -euo pipefail
out=${1:?usage: contract/plugin-zip.sh <path to write the zip>}
here=$(cd "$(dirname "$0")" && pwd)
case $out in /*) ;; *) out=$PWD/$out ;; esac
(cd "$here" && GOWORK=off go test -count=1 -run 'TestPluginListing|TestAuthProblems|TestClaudePlugin' .)
rm -f "$out"
(cd "$here/plugin" && zip -X -r -q "$out" plugin.json mcp.json skills assets)
echo "$out"
