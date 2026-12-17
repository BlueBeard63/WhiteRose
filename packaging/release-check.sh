#!/bin/sh
# Read-only checks: never create/push a tag or publish a release here.
set -eu
die() { echo "release: $*" >&2; exit 1; }
[ "$#" = 3 ] || die "usage: release-check.sh REPO VERSION COMMIT"
repo=$1 version=$2 commit=$3
case "$version" in ""|*[!0-9A-Za-z.+-]*) die "invalid version" ;; esac
case "$commit" in ""|*[!0-9a-f]*) die "expected a full commit SHA" ;; esac
[ "${#commit}" = 40 ] || die "expected a full commit SHA"
[ "$(git rev-parse HEAD)" = "$commit" ] || die "HEAD changed since this release started"
git diff --quiet || die "commit tracked changes before releasing"
git diff --cached --quiet || die "commit staged changes before releasing"
[ -z "$(git ls-files --others --exclude-standard)" ] || die "commit or ignore untracked files before releasing"
# A local-only commit cannot be the target of a GitHub release.
remote=$(gh api "repos/$repo/commits/$commit" --jq .sha) || die "cannot verify the commit on GitHub; push it first"
[ "$remote" = "$commit" ] || die "GitHub returned a different commit"
tag="v$version"
# A list query distinguishes an absent tag (empty success) from auth/network
# failures. Never silently reuse a pre-existing tag, even with --target.
existing=$(gh api "repos/$repo/git/matching-refs/tags/$tag" \
    --jq ".[] | select(.ref == \"refs/tags/$tag\") | .object.sha") || die "cannot verify existing release tags"
[ -z "$existing" ] || die "$tag already exists; refusing to reuse or move it"
echo "Release source verified: $tag -> $commit" >&2
