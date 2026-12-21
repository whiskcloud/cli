#!/usr/bin/env bash
set -euo pipefail
out=${1:?usage: contract/plugin-zip.sh <path to write the zip> [claude]}
for=${2:-openai}
here=$(cd "$(dirname "$0")" && pwd)
case $out in /*) ;; *) out=$PWD/$out ;; esac
(cd "$here" && GOWORK=off go test -count=1 -run 'TestPluginListing|TestAuthProblems|TestClaudePlugin' .)
(cd "$here/../control-plane" && go test -count=1 -run 'TestPluginReadmeNamesEveryChange' ./internal/mcp)
rm -f "$out"
case $for in
openai) (cd "$here/plugin" && zip -X -r -q "$out" plugin.json mcp.json skills assets) ;;
claude)
  stage=$(mktemp -d)
  trap 'rm -rf "$stage"' EXIT
  cp -R "$here/plugin/README.md" "$here/plugin/.mcp.json" "$here/plugin/skills" "$stage/"
  cp "$here/plugin/.claude-plugin/plugin.json" "$stage/plugin.json"
  (cd "$stage" && zip -X -r -q "$out" plugin.json README.md .mcp.json skills)
  ;;
*) echo "usage: contract/plugin-zip.sh <path to write the zip> [claude]" >&2; exit 2 ;;
esac
echo "$out"
