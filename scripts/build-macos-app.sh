#!/bin/sh
# Builds "build/OpenLog.app", the macOS application, and "build/OpenLog
# Server.app", the multi-op network server with its window. The contest
# definitions and band plan are built into the binaries; the country
# files and call database are downloaded on first start. LICENSE and
# THIRD_PARTY_LICENSES.txt (scripts/mklicenses) go in Contents/Resources.
# The headless server (openlog-server, configured from a web page) is not
# an app: build it with go build ./cmd/openlog-server.
# Set DMG=1 to also make the installer disk image
# build/OpenLog-VERSION-macos-ARCH.dmg: both apps and a link to
# Applications to drag them onto. VERSION defaults to version.Number
# (scripts/version.sh).
set -eu
cd "$(dirname "$0")/.."

NAME="OpenLog"
VERSION="${VERSION:-$(./scripts/version.sh)}"
ARCH="$(go env GOARCH)"
APP="build/$NAME.app"
SERVERAPP="build/$NAME Server.app"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "making icon"
go run ./scripts/mkicon -size 1024 "$WORK/icon.png"
mkdir "$WORK/icon.iconset"
for s in 16 32 128 256 512; do
	sips -z $s $s "$WORK/icon.png" --out "$WORK/icon.iconset/icon_${s}x${s}.png" >/dev/null
	sips -z $((s * 2)) $((s * 2)) "$WORK/icon.png" --out "$WORK/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$WORK/icon.iconset" -o "$WORK/icon.icns"

# bundle APP DISPLAYNAME BUNDLEID EXECUTABLE builds ./cmd/EXECUTABLE into
# the application bundle APP.
bundle() {
	rm -rf "$1"
	mkdir -p "$1/Contents/MacOS" "$1/Contents/Resources"
	echo "building $4"
	CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o "$1/Contents/MacOS/$4" "./cmd/$4"
	cp LICENSE "$1/Contents/Resources/LICENSE"
	go run ./scripts/mklicenses -o "$1/Contents/Resources/THIRD_PARTY_LICENSES.txt" "./cmd/$4"
	cp "$WORK/icon.icns" "$1/Contents/Resources/icon.icns"
	cat > "$1/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>$2</string>
	<key>CFBundleDisplayName</key><string>$2</string>
	<key>CFBundleIdentifier</key><string>$3</string>
	<key>CFBundleExecutable</key><string>$4</string>
	<key>CFBundleIconFile</key><string>icon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$VERSION</string>
	<key>CFBundleVersion</key><string>$VERSION</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
	<key>NSHighResolutionCapable</key><true/>
	<key>NSLocalNetworkUsageDescription</key><string>$2 finds and talks to the other stations of a multi-op contest station on the local network.</string>
</dict>
</plist>
PLIST
	# Ad-hoc signature so Apple Silicon runs the bundle; not notarized.
	codesign --force --deep --sign - "$1"
	echo "built $1"
}

bundle "$APP" "$NAME" io.github.muumif.openlog openlog-desktop
bundle "$SERVERAPP" "$NAME Server" io.github.muumif.openlog.server openlog-server-desktop

if [ "${DMG:-}" = 1 ]; then
	DMGFILE="build/OpenLog-$VERSION-macos-$ARCH.dmg"
	mkdir "$WORK/dmg"
	cp -R "$APP" "$SERVERAPP" "$WORK/dmg/"
	ln -s /Applications "$WORK/dmg/Applications"
	cp LICENSE "$WORK/dmg/LICENSE.txt"
	rm -f "$DMGFILE"
	hdiutil create -volname "$NAME $VERSION" -srcfolder "$WORK/dmg" -fs HFS+ -format UDZO "$DMGFILE" >/dev/null
	echo "built $DMGFILE"
fi
