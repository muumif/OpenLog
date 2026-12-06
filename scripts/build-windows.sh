#!/bin/sh
# Builds the Windows installer build/OpenLog-VERSION-windows-amd64-setup.exe
# (NSIS): the desktop app with its icon and version resource, the command
# line, LICENSE and THIRD_PARTY_LICENSES.txt (scripts/mklicenses). The
# contest definitions and band plan are built in; the country files and
# call database are downloaded by the app on first start.
#
# Run it on Windows in Git Bash or MSYS2 with Go, a MinGW-w64 gcc and
# windres (Fyne needs cgo) and NSIS's makensis on PATH. The release
# workflow (.github/workflows/release.yml) does. VERSION defaults to
# version.Number (scripts/version.sh). NOINSTALLER=1 stops after the
# programs in build/openlog-VERSION-windows-amd64.
set -eu
cd "$(dirname "$0")/.."

case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) ;;
*) echo "build on Windows (Git Bash or MSYS2): the desktop app needs cgo with MinGW-w64" >&2; exit 1 ;;
esac

VERSION="${VERSION:-$(./scripts/version.sh)}"
ARCH="$(go env GOARCH)"
OUT="build/openlog-$VERSION-windows-$ARCH"
SYSO="cmd/openlog-desktop/rsrc_windows_$ARCH.syso"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK" "$SYSO"' EXIT

MISSING=""
for tool in gcc windres; do
	command -v "$tool" >/dev/null 2>&1 || MISSING="$MISSING $tool"
done
[ "${NOINSTALLER:-}" = 1 ] || command -v makensis >/dev/null 2>&1 || MISSING="$MISSING makensis"
if [ -n "$MISSING" ]; then
	echo "missing build tools:$MISSING (MinGW-w64 gives gcc and windres, NSIS gives makensis)" >&2
	exit 1
fi

rm -rf "$OUT"
mkdir -p "$OUT"

echo "making icon"
go run ./scripts/mkicon "$OUT/openlog.ico"

# The version resource wants four numbers; a pre-release suffix is dropped.
NUMS="$(echo "$VERSION" | sed 's/[-+].*//' | tr . ,),0"
cp "$OUT/openlog.ico" "$WORK/openlog.ico"
cat > "$WORK/openlog.rc" <<RC
1 ICON "openlog.ico"
1 VERSIONINFO
FILEVERSION $NUMS
PRODUCTVERSION $NUMS
FILEOS 0x40004
FILETYPE 0x1
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "040904B0"
    BEGIN
      VALUE "CompanyName", "muumif"
      VALUE "FileDescription", "OpenLog contest logger"
      VALUE "FileVersion", "$VERSION"
      VALUE "InternalName", "openlog-desktop"
      VALUE "LegalCopyright", "Copyright (C) 2026 muumif, GPL-3.0-or-later"
      VALUE "OriginalFilename", "openlog-desktop.exe"
      VALUE "ProductName", "OpenLog"
      VALUE "ProductVersion", "$VERSION"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x409, 1200
  END
END
RC
(cd "$WORK" && windres -O coff -i openlog.rc -o openlog.syso)
cp "$WORK/openlog.syso" "$SYSO"

echo "building desktop app"
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$OUT/openlog-desktop.exe" ./cmd/openlog-desktop
rm -f "$SYSO"

echo "building command line"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT/openlog.exe" ./cmd/openlog

echo "collecting licences"
sed 's/$/\r/' LICENSE > "$OUT/LICENSE.txt"
go run ./scripts/mklicenses -o "$WORK/licenses.txt" ./cmd/openlog-desktop ./cmd/openlog
sed 's/$/\r/' "$WORK/licenses.txt" > "$OUT/THIRD_PARTY_LICENSES.txt"
echo "built $OUT"

[ "${NOINSTALLER:-}" = 1 ] && exit 0

SETUP="build/OpenLog-$VERSION-windows-$ARCH-setup.exe"
echo "making installer"
makensis -V2 -DVERSION="$VERSION" -DVERSIONNUMS="$(echo "$NUMS" | tr , .)" \
	-DSRC="$(cygpath -w "$PWD/$OUT")" -DOUTFILE="$(cygpath -w "$PWD/$SETUP")" scripts/windows/openlog.nsi
echo "built $SETUP"
