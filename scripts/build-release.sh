#!/bin/sh
# Builds every release binary into dist/ with SHA256SUMS and version.json.
# version.json has the "platforms" shape served by GET /api/device/version.
# Usage: scripts/build-release.sh X.Y.Z
set -eu

version=${1:-}
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
	echo "usage: $0 X.Y.Z" >&2
	exit 2
fi
repo=${GITHUB_REPOSITORY:-IvanCCO/k2n-sync}
base="https://github.com/$repo/releases/download/v$version"

rm -rf dist
mkdir dist
for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
	os=${target%/*}
	arch=${target#*/}
	ext=
	[ "$os" = windows ] && ext=.exe
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
		-ldflags "-s -w -X github.com/IvanCCO/k2n-sync/internal/buildinfo.Version=$version" \
		-o "dist/k2n-sync-$os-$arch$ext" ./cmd/k2n-sync
done

cd dist
sha256sum k2n-sync-* > SHA256SUMS
{
	printf '{\n  "latestVersion": "%s",\n  "platforms": {\n' "$version"
	sep=
	for file in k2n-sync-*; do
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
