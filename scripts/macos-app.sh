#!/bin/sh
# Wraps dist/k2n-sync-darwin-ARCH in "K2N Sync.app", which declares the
# k2n-sync:// scheme and runs without a Dock icon, and zips it to
# dist/k2n-sync-darwin-ARCH.app.zip. Run on macOS after build-release.sh.
# Usage: scripts/macos-app.sh X.Y.Z ARCH
set -eu

version=$1
arch=$2
binary=dist/k2n-sync-darwin-$arch
work=$(mktemp -d)
app="$work/K2N Sync.app"
mkdir -p "$app/Contents/MacOS"
cp "$binary" "$app/Contents/MacOS/k2n-sync"
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>K2N Sync</string>
	<key>CFBundleDisplayName</key><string>K2N Sync</string>
	<key>CFBundleIdentifier</key><string>com.github.ivancco.k2n-sync</string>
	<key>CFBundleExecutable</key><string>k2n-sync</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleVersion</key><string>$version</string>
	<key>CFBundleShortVersionString</key><string>$version</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHighResolutionCapable</key><true/>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLName</key><string>com.github.ivancco.k2n-sync</string>
			<key>CFBundleURLSchemes</key><array><string>k2n-sync</string></array>
		</dict>
	</array>
</dict>
</plist>
PLIST
# Ad hoc signature: Apple Silicon runs only signed code. Not notarized.
codesign --force --deep --sign - "$app"
(cd "$work" && ditto -c -k --keepParent "K2N Sync.app" app.zip)
mv "$work/app.zip" "dist/k2n-sync-darwin-$arch.app.zip"
rm -rf "$work"
