#!/usr/bin/env bash
set -euo pipefail

OUTPUT_FILE="${1:-ARCHITECTURE.md}"
ROOT_NAME="$(basename "$(pwd)")"

{
  echo "# Project Structure"
  echo ""
  echo '```text'
  echo "${ROOT_NAME}/"
  find . -maxdepth 4 \
    -not -path '*/.*' \
    -not -path './bin*' \
    -not -path './vendor*' \
	-not -path './scripts*' \
    | sort \
    | sed '1d; s|^\./||; s|[^/]*/|│   |g; s|│   \([^│]\)|├── \1|'
  echo '```'
} > "$OUTPUT_FILE"

echo "Saved folder structure to $OUTPUT_FILE"