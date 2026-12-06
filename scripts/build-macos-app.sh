#!/bin/sh
# Builds "build/OpenLog.app", a macOS application. The contest definitions
# and band plan are built into the binary; the country files and call
# database are downloaded by the app on first start. LICENSE and
# THIRD_PARTY_LICENSES.txt (scripts/mklicenses) go in Contents/Resources.
# Set DMG=1 to also make the installer disk image
# build/OpenLog-VERSION-macos-ARCH.dmg: the app and a link to
# Applications to drag it onto. VERSION defaults to version.Number
# (scripts/version.sh).
set -eu
cd "$(dirname "$0")/.."

NAME="OpenLog"
VERSION="${VERSION:-$(./scripts/version.sh)}"
ARCH="$(go env GOARCH)"
APP="build/$NAME.app"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

echo "building binary"
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o "$APP/Contents/MacOS/openlog-desktop" ./cmd/openlog-desktop

echo "collecting licences"
cp LICENSE "$APP/Contents/Resources/LICENSE"
go run ./scripts/mklicenses -o "$APP/Contents/Resources/THIRD_PARTY_LICENSES.txt" ./cmd/openlog-desktop

echo "making icon"
go run ./scripts/mkicon -size 1024 "$WORK/icon.png"
mkdir "$WORK/icon.iconset"
for s in 16 32 128 256 512; do
	sips -z $s $s "$WORK/icon.png" --out "$WORK/icon.iconset/icon_${s}x${s}.png" >/dev/null
	sips -z $((s * 2)) $((s * 2)) "$WORK/icon.png" --out "$WORK/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$WORK/icon.iconset" -o "$APP/Contents/Resources/icon.icns"

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>$NAME</string>
	<key>CFBundleDisplayName</key><string>$NAME</string>
	<key>CFBundleIdentifier</key><string>io.github.muumif.openlog</string>
	<key>CFBundleExecutable</key><string>openlog-desktop</string>
	<key>CFBundleIconFile</key><string>icon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$VERSION</string>
	<key>CFBundleVersion</key><string>$VERSION</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
	<key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST

# Ad-hoc signature so Apple Silicon runs the bundle; not notarized.
codesign --force --deep --sign - "$APP"
echo "built $APP"

if [ "${DMG:-}" = 1 ]; then
	DMGFILE="build/OpenLog-$VERSION-macos-$ARCH.dmg"
	mkdir "$WORK/dmg"
	cp -R "$APP" "$WORK/dmg/"
	ln -s /Applications "$WORK/dmg/Applications"
	cp LICENSE "$WORK/dmg/LICENSE.txt"
	rm -f "$DMGFILE"
	hdiutil create -volname "$NAME $VERSION" -srcfolder "$WORK/dmg" -fs HFS+ -format UDZO "$DMGFILE" >/dev/null
	echo "built $DMGFILE"
fi
