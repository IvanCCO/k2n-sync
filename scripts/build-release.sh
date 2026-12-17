#!/bin/sh
# Builds release binaries into dist/.
# Usage: scripts/build-release.sh X.Y.Z [os/arch ...]   (default: all six)
#
# macOS binaries need cgo for the menu bar icon, so they are built on macOS;
# built elsewhere they work without the icon. Windows binaries are GUI
# programs, so start at login opens no console window.
set -eu

version=${1:-}
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
	echo "usage: $0 X.Y.Z [os/arch ...]" >&2
	exit 2
fi
shift
targets=${*:-darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64}

mkdir -p dist
for target in $targets; do
	os=${target%/*}
	arch=${target#*/}
	ext=
	ldflags="-s -w -X github.com/IvanCCO/k2n-sync/internal/buildinfo.Version=$version"
	cgo=0
	case $os in
	windows)
		ext=.exe
		ldflags="$ldflags -H windowsgui"
		;;
	darwin)
		if [ "$(uname -s)" = Darwin ]; then
			cgo=1
		else
			echo "warning: $target built without cgo has no menu bar icon" >&2
		fi
		;;
	esac
	CGO_ENABLED=$cgo GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$ldflags" \
		-o "dist/k2n-sync-$os-$arch$ext" ./cmd/k2n-sync
done
