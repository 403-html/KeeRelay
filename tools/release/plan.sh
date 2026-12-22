#!/usr/bin/env bash
# Select the release for a push. The output has lines for GITHUB_OUTPUT.
# Input: GITHUB_REF, GITHUB_SHA, GH_REPO and the program gh.
set -euo pipefail

image=ghcr.io/403-html/keerelay-server
channel="" version="" name="${GITHUB_SHA:0:12}" tags=""
case "$GITHUB_REF" in
  refs/heads/main)
    channel=edge name=edge tags="${image}:sha-${GITHUB_SHA}"
    # Runs can end out of order. Only the head of main moves "edge".
    if [ "$(gh api "repos/${GH_REPO}/commits/main" --jq .sha)" = "$GITHUB_SHA" ]; then
      tags="${tags},${image}:edge"
    fi
    ;;
  refs/tags/*)
    version="${GITHUB_REF#refs/tags/}"
    if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      echo "${version} is not a version, for example v1.2.3" >&2
      exit 1
    fi
    # "behind" means that main has this commit and newer ones.
    status=$(gh api "repos/${GH_REPO}/compare/main...${GITHUB_SHA}" --jq .status)
    if [ "$status" != identical ] && [ "$status" != behind ]; then
      echo "${version} is not on main" >&2
      exit 1
    fi
    channel=latest name="$version" tags="${image}:${version},${image}:latest"
    ;;
esac

echo "channel=${channel}"
echo "version=${version}"
echo "name=${name}"
echo "tags=${tags}"
