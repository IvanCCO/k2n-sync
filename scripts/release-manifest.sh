#!/bin/sh
# Writes dist/SHA256SUMS for every file in dist/ and dist/version.json for
# the plain binaries, in the "platforms" shape served by
# GET /api/device/version (the updater replaces the running binary, also
# the one inside the macOS app).
# Usage: scripts/release-manifest.sh X.Y.Z
set -eu

version=$1
repo=${GITHUB_REPOSITORY:-IvanCCO/k2n-sync}
base="https://github.com/$repo/releases/download/v$version"

cd dist
rm -f SHA256SUMS version.json
sha256sum k2n-sync-* > SHA256SUMS
{
	printf '{\n  "latestVersion": "%s",\n  "platforms": {\n' "$version"
	sep=
	for file in k2n-sync-*; do
		case $file in *.zip) continue ;; esac
		key=${file#k2n-sync-}
		key=${key%.exe}
		sum=$(sha256sum "$file" | cut -d' ' -f1)
		bytes=$(wc -c < "$file" | tr -d ' ')
		printf '%s    "%s": { "url": "%s/%s", "sha256": "%s", "bytes": %s }' "$sep" "$key" "$base" "$file" "$sum" "$bytes"
		sep=',
'
	done
	printf '\n  }\n}\n'
} > version.json
cat SHA256SUMS
