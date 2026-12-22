#!/usr/bin/env bash
# Publish the files in dist/. There is one "edge" prerelease with new
# files each time. A version is a new release and stays as it is.
# Input: CHANNEL, VERSION, GITHUB_SHA, GH_REPO and the program gh.
set -euo pipefail

if [ "$CHANNEL" = latest ]; then
  gh release create "$VERSION" --verify-tag --latest --title "$VERSION" --generate-notes dist/*
  exit 0
fi

# Runs can end out of order. Only the head of main moves the tag.
head=$(gh api "repos/${GH_REPO}/commits/main" --jq .sha)
if [ "$head" != "$GITHUB_SHA" ]; then
  echo "main is at ${head}. The run for that commit updates edge."
  exit 0
fi

# Read the old commit of the tag before the tag moves.
old=$(gh api "repos/${GH_REPO}/git/refs/tags/edge" --jq .object.sha 2>/dev/null) || old=""
notes=$(mktemp)
trap 'rm -f "$notes"' EXIT
{
  # GitHub always shows the date of the first edge release.
  printf '%s\n' "**Built:** $(date -u '+%Y-%m-%d %H:%M') UTC from ${GITHUB_SHA}" '' '> [!WARNING]' \
    '> This is a development build of `main`. It changes with each push.' \
    '> Do not use it for your only copy of a database.' '' \
    '## Server image' '' '```sh' 'docker pull ghcr.io/403-html/keerelay-server:edge' '```'
  if [ -n "$old" ] && [ "$old" != "$GITHUB_SHA" ]; then
    printf '%s\n' '' '## Changes since the previous edge build' ''
    # Merge commits only repeat the PR title, so skip them.
    gh api "repos/${GH_REPO}/compare/${old}...${GITHUB_SHA}" \
      --jq '.commits[] | select(.parents | length == 1) | "- " + (.commit.message | split("\n")[0])'
    printf '%s\n' '' "[Full diff](https://github.com/${GH_REPO}/compare/${old}...${GITHUB_SHA})"
  fi
} > "$notes"

if gh release view edge >/dev/null 2>&1; then
  gh api -X PATCH "repos/${GH_REPO}/git/refs/tags/edge" -f sha="$GITHUB_SHA" -F force=true >/dev/null
  gh release edit edge --prerelease --notes-file "$notes"
else
  gh release create edge --prerelease --target "$GITHUB_SHA" --title edge --notes-file "$notes"
fi
gh release upload edge dist/* --clobber
# Remove old archives last, so that the download links always work.
for asset in $(gh release view edge --json assets --jq '.assets[].name'); do
  [ -e "dist/${asset}" ] || gh release delete-asset edge "$asset" -y
done
