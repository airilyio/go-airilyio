#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
curl --fail --silent --show-error --retry 2 --max-time 30 \
  https://raw.githubusercontent.com/airilyio/airilyio/c8a3a8b5015e4d4a72b702f71d7910e2f2cc5ba9/openapi.yaml \
  | cmp openapi.yaml -
