#!/usr/bin/env bash
# Run in a full checkout with tags. Print the version used by both the
# ARM64 build and the publisher. "dev" means test without publishing.
set -euo pipefail
number='(0|[1-9][0-9]*)'
subject=$(git log -1 --format=%s)
if [[ $subject == *'[skip release]'* ]]; then
    echo dev
    exit 0
fi

tags=$(git tag --list 'v*' --sort=-version:refname)
while read -r tag; do
    [[ $tag =~ ^v$number\.$number\.$number$ ]] || continue
    version=${tag#v}
    if [[ $(git rev-parse "$tag^{commit}") == "$(git rev-parse HEAD)" ]]; then
        # A retry may need to finish publishing a tag that already exists.
        echo "$version"
    elif git merge-base --is-ancestor HEAD "$tag"; then
        # Never turn an old run into a new release after a newer push shipped.
        echo dev
    elif ! git merge-base --is-ancestor "$tag" HEAD; then
        echo "Latest release $tag is outside this branch's history" >&2
        exit 1
    else
        # A normal push starts a new minor release. Only an explicit
        # hotfix on the tip of master may increment the patch component.
        IFS=. read -r major minor patch <<< "$version"
        hotfix='^hotfix(\([^)]+\))?:'
        if [[ $subject =~ $hotfix || $subject == *'[hotfix]'* ]]; then
            echo "$major.$minor.$((patch + 1))"
        else
            echo "$major.$((minor + 1)).0"
        fi
    fi
    exit 0
done <<< "$tags"
echo 1.0.0
