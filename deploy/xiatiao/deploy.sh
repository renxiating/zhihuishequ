#!/usr/bin/env bash
set -Eeuo pipefail

root=/opt/xiatiao
sha=${1:-}
[[ $# -eq 1 && $sha =~ ^[0-9a-f]{40}$ ]] || { echo 'Expected a full commit SHA' >&2; exit 2; }
cd "$root"
exec 9>"$root/deploy.lock"
flock 9

git --git-dir=source.git -c http.lowSpeedLimit=1024 -c http.lowSpeedTime=45 fetch --no-tags origin +refs/heads/main:refs/heads/main
tip=$(git --git-dir=source.git rev-parse refs/heads/main)
if [[ "$sha" != "$tip" ]]; then
    echo "Skipped $sha because main is now $tip"
    exit 0
fi

compose=(docker compose --project-directory "$root" -f "$root/compose.yaml")
previous=
if [[ -f current ]]; then
    read -r previous < current
    [[ $previous =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid release record' >&2; exit 2; }
fi

stage=$(mktemp -d "$root/build.XXXXXXXX")
trap 'find "$stage" -depth -delete' EXIT
git --git-dir=source.git archive "$sha" frontend smartcomunity | tar -x -C "$stage"
for service in frontend backend; do
    dir=$service
    if [[ $service == backend ]]; then dir=smartcomunity; fi
    image="xiatiao-$service:$sha"
    if ! docker image inspect "$image" >/dev/null 2>&1; then
        docker build --tag "$image" "$stage/$dir"
    fi
done

# A newer push can arrive while images are building.
remote=$(git --git-dir=source.git ls-remote origin refs/heads/main)
if [[ ${remote%%[[:space:]]*} != "$sha" ]]; then
    echo "Skipped $sha because main moved during the build"
    exit 0
fi

export XIATIAO_RELEASE="$sha"
if "${compose[@]}" up -d --no-build --wait --wait-timeout 100 &&
   curl -fsS --max-time 8 http://127.0.0.1:8188/api/v1/notices |
       python3 -c 'import json, sys; sys.exit(json.load(sys.stdin).get("code") != 200)'; then
    printf '%s\n' "$sha" > current.tmp
    mv current.tmp current
    echo "Deployed $sha"
else
    if [[ -n "$previous" && "$previous" != "$sha" ]]; then
        XIATIAO_RELEASE="$previous" "${compose[@]}" up -d --no-build --wait --wait-timeout 100
        echo "Restored $previous" >&2
    fi
    exit 1
fi
