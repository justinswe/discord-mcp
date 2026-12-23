#!/usr/bin/env bash
set -euo pipefail

project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd -- "$project_dir"

if [[ ! -x bin/discord-mcp ]]; then
    printf '%s\n' 'Build the server first: go build -o bin/discord-mcp ./cmd/discord-mcp' >&2
    exit 1
fi

exec ./bin/discord-mcp "$@"
