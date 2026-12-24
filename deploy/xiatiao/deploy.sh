#!/usr/bin/env bash
set -Eeuo pipefail

root=/opt/xiatiao
sha=${1:-}
if [[ $# -eq 1 && $sha == base ]]; then
    git --git-dir="$root/source.git" rev-parse --verify refs/heads/main 2>/dev/null || true
    exit 0
fi
[[ $# -eq 1 && $sha =~ ^[0-9a-f]{40}$ ]] || { echo 'Expected a full commit SHA' >&2; exit 2; }
cd "$root"
exec 9>"$root/deploy.lock"
flock 9

source_git=(git --git-dir=source.git)
main_tip() {
    curl -fsS --retry 2 --connect-timeout 6 --max-time 12 \
        -H 'Cache-Control: no-cache' \
        "https://api.github.com/repos/renxiating/zhihuishequ/git/ref/heads/main?deploy=$(date +%s%N)" |
        python3 -c 'import json,sys; print(json.load(sys.stdin)["object"]["sha"])'
}

tip=$(main_tip)
[[ $tip =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid main branch response' >&2; exit 1; }
if [[ "$sha" != "$tip" ]]; then
    echo "Skipped $sha because main has moved"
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
bundle="$stage/source.bundle"
# The bundle enters git as data and cannot change the server deployment scripts.
timeout 900 python3 -c '
import sys
limit = 512 * 1024 * 1024
written = 0
while chunk := sys.stdin.buffer.read(1024 * 1024):
    written += len(chunk)
    if written > limit:
        sys.exit("Deployment bundle exceeds 512 MiB")
    sys.stdout.buffer.write(chunk)
' > "$bundle"
if [[ -s "$bundle" ]]; then
    [[ "$("${source_git[@]}" bundle list-heads "$bundle" HEAD)" == "$sha HEAD" ]] || {
        echo 'The received bundle does not match the tested commit' >&2
        exit 2
    }
    if ! "${source_git[@]}" cat-file -e "$sha^{commit}" 2>/dev/null; then
        "${source_git[@]}" fetch --no-tags "$bundle" HEAD
    fi
fi
"${source_git[@]}" cat-file -e "$sha^{commit}"
"${source_git[@]}" archive "$sha" frontend smartcomunity | tar -x -C "$stage"
for service in frontend backend; do
    dir=$service
    if [[ $service == backend ]]; then dir=smartcomunity; fi
    image="xiatiao-$service:$sha"
    if ! docker image inspect "$image" >/dev/null 2>&1; then
        docker build --tag "$image" "$stage/$dir"
    fi
done

# A newer push can arrive while images are building.
tip=$(main_tip)
[[ $tip =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid main branch response' >&2; exit 1; }
if [[ "$sha" != "$tip" ]]; then
    echo "Skipped $sha because main moved during the build"
    exit 0
fi

# Only remove exited application containers and SHA-tagged images from this Compose project.
prune_old_releases() {
    local current_release=$1 rollback_release=$2
    local service container repository tag
    for service in frontend backend; do
        while read -r container; do
            [[ -n "$container" && "$container" != "xiatiao-$service" ]] || continue
            docker container rm "$container" || echo "Retained container $container"
        done < <(docker container ls --all --filter status=exited \
            --filter label=com.docker.compose.project=xiatiao \
            --filter "label=com.docker.compose.service=$service" --format '{{.Names}}')

        while read -r repository tag; do
            [[ "$repository" == "xiatiao-$service" && $tag =~ ^[0-9a-f]{40}$ ]] || continue
            [[ "$tag" != "$current_release" && "$tag" != "$rollback_release" ]] || continue
            docker image rm "$repository:$tag" || echo "Retained image $repository:$tag"
        done < <(docker image ls --format '{{.Repository}} {{.Tag}}' "xiatiao-$service")
    done
}

export XIATIAO_RELEASE="$sha"
if "${compose[@]}" up -d --no-build --wait --wait-timeout 100 &&
   curl -fsS --max-time 8 http://127.0.0.1:8188/api/v1/notices |
       python3 -c 'import json, sys; sys.exit(json.load(sys.stdin).get("code") != 200)'; then
    if [[ -n "$previous" && "$previous" != "$sha" ]]; then
        printf '%s\n' "$previous" > previous.tmp
        mv previous.tmp previous
    fi
    rollback_release=
    if [[ -f previous ]]; then
        read -r rollback_release < previous
        [[ $rollback_release =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid rollback release record' >&2; exit 2; }
    fi
    printf '%s\n' "$sha" > current.tmp
    mv current.tmp current
    "${source_git[@]}" update-ref refs/heads/main "$sha"
    prune_old_releases "$sha" "$rollback_release"
    echo "Deployed $sha"
else
    if [[ -n "$previous" && "$previous" != "$sha" ]]; then
        XIATIAO_RELEASE="$previous" "${compose[@]}" up -d --no-build --wait --wait-timeout 100
        echo "Restored $previous" >&2
    fi
    exit 1
fi
