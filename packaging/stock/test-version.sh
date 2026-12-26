#!/usr/bin/env bash
set -euo pipefail
script=$(cd "$(dirname "$0")" && pwd)/release-version.sh
repo=$(mktemp -d)
trap 'rm -rf -- "$repo"' EXIT
cd "$repo"
git init -q -b master
git config user.name 'Release test'
git config user.email 'test@example.invalid'

expect() {
    local got
    got=$(bash "$script")
    [[ $got == "$1" ]] || { echo "Expected $1, got $got" >&2; exit 1; }
}

git commit -qm initial --allow-empty
expect 1.0.0
git tag -a v1.0.0 -m initial
git commit -qm update --allow-empty
git tag v1.1.5-rc.1
git tag v2.0.0-beta
expect 1.1.0
git tag v1.1.0
expect 1.1.0
git commit -qm 'feat: add news' --allow-empty
expect 1.2.0
git tag v1.2.0
git commit -qm 'ci: change release settings [skip release]' --allow-empty
expect dev
git commit -qm 'hotfix: restore feed' --allow-empty
expect 1.2.1
git tag v1.2.1
expect 1.2.1
git commit -qm 'hotfix(news): fix reconnect' --allow-empty
expect 1.2.2
git tag v1.2.9
git commit -qm 'Merge pull request #10 [hotfix]' --allow-empty
expect 1.2.10
git tag -a v1.2.10 -m tenth
expect 1.2.10
git commit -qm 'feat: document hotfix rules' --allow-empty
expect 1.3.0
git checkout -q --detach v1.1.0
expect dev
git commit -qm 'diverged' --allow-empty
if bash "$script" 2>/dev/null; then exit 1; fi
echo 'Release version checks passed.'
