#!/usr/bin/env bash
set -euo pipefail

sha=${SSH_ORIGINAL_COMMAND:-}
[[ $sha == base || $sha =~ ^[0-9a-f]{40}$ ]] || { echo 'Expected a full commit SHA' >&2; exit 2; }
exec sudo -n /usr/local/sbin/xiatiao-deploy "$sha"
