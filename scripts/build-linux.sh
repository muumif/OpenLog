#!/bin/sh
# Builds "build/openlog-VERSION-linux-ARCH", a Linux bundle: the desktop
# app, the command line and the multi-op network server (openlog-server,
# headless with a web admin page; openlog-server-desktop, its window)
# (contest definitions and band plan built in;
# the country files and call database are downloaded on first start), an
# icon, a .desktop entry, install.sh, LICENSE and THIRD_PARTY_LICENSES.txt
# (scripts/mklicenses). Run it on Linux (Fyne needs cgo;
# see CONTRIBUTING.md for the packages). The desktop app supports X11 and Wayland; set
# X11=1 or WAYLAND=1 to build for one only (fewer -dev packages). Set TAR=1
# to also make a .tar.gz, DEB=1 to also make the Debian/Ubuntu package
# build/openlog_VERSION_ARCH.deb (needs dpkg-deb). VERSION defaults to
# version.Number (scripts/version.sh).
set -eu
cd "$(dirname "$0")/.."

[ "$(uname -s)" = Linux ] || { echo "build on Linux: the desktop app needs cgo and the system's OpenGL/X11 libraries" >&2; exit 1; }

NAME="OpenLog"
ID="io.github.muumif.openlog" # Fyne app ID (internal/ui/desktop)
VERSION="${VERSION:-$(./scripts/version.sh)}"
ARCH="$(go env GOARCH)"
# GLFW's build tags: none builds X11 and Wayland, x11 or wayland just one.
TAGS=""
[ "${X11:-}" = 1 ] && TAGS="x11"
[ "${WAYLAND:-}" = 1 ] && TAGS="wayland"
[ "${X11:-}" = 1 ] && [ "${WAYLAND:-}" = 1 ] && TAGS=""

# The cgo libraries the desktop build links (go-gl asks pkg-config for gl,
# GLFW includes and links the X11 / Wayland libraries); check them before
# a long build and name the packages that provide the missing ones.
X11_PC="x11 xext xrandr xxf86vm xi xcursor xinerama"
WL_PC="egl wayland-client wayland-cursor wayland-egl xkbcommon"
case "$TAGS" in
x11) NEED="gl $X11_PC" ;;
wayland) NEED="gl $WL_PC" ;;
*) NEED="gl $X11_PC $WL_PC" ;;
esac

# Distribution family from os-release: debian, fedora, arch, suse, alpine.
FAMILY=""
if [ -r /etc/os-release ]; then
	for id in $(. /etc/os-release && echo "${ID:-} ${ID_LIKE:-}"); do
		case "$id" in
		debian | ubuntu) FAMILY=debian ;;
		fedora | rhel | centos) FAMILY=fedora ;;
		arch) FAMILY=arch ;;
		suse | opensuse*) FAMILY=suse ;;
		alpine) FAMILY=alpine ;;
		*) continue ;;
		esac
		break
	done
fi

# pkgname prints the package providing a tool or pkg-config module.
pkgname() {
	case "$FAMILY:$1" in
	*:cc) echo gcc ;;
	debian:pkg-config | suse:pkg-config) echo pkg-config ;;
	fedora:pkg-config) echo pkgconf-pkg-config ;;
	*:pkg-config) echo pkgconf ;;
	debian:gl) echo libgl-dev ;;
	fedora:gl) echo libglvnd-devel ;;
	arch:gl) echo libglvnd ;;
	suse:gl) echo Mesa-libGL-devel ;;
	alpine:gl) echo mesa-dev ;;
	debian:egl) echo libegl-dev ;;
	fedora:egl) echo libglvnd-devel ;;
	arch:egl) echo libglvnd ;;
	suse:egl) echo Mesa-libEGL-devel ;;
	alpine:egl) echo mesa-dev ;;
	debian:wayland-*) echo libwayland-dev ;;
	alpine:wayland-*) echo wayland-dev ;;
	fedora:wayland-* | suse:wayland-*) echo wayland-devel ;;
	arch:wayland-*) echo wayland ;;
	debian:x* | alpine:x*) echo "lib$1-dev" ;; # libx11-dev, libxext-dev, libxkbcommon-dev ...
	arch:x*) echo "lib$1" ;;
	fedora:xkbcommon | suse:xkbcommon) echo libxkbcommon-devel ;;
	fedora:x11 | suse:x11) echo libX11-devel ;;
	fedora:xext | suse:xext) echo libXext-devel ;;
	fedora:xrandr | suse:xrandr) echo libXrandr-devel ;;
	fedora:xxf86vm | suse:xxf86vm) echo libXxf86vm-devel ;;
	fedora:xi | suse:xi) echo libXi-devel ;;
	fedora:xcursor | suse:xcursor) echo libXcursor-devel ;;
	fedora:xinerama | suse:xinerama) echo libXinerama-devel ;;
	*) echo "$1" ;;
	esac
}

MISSING=""
command -v cc >/dev/null 2>&1 || command -v gcc >/dev/null 2>&1 || MISSING="cc"
command -v pkg-config >/dev/null 2>&1 || MISSING="$MISSING pkg-config"
if command -v pkg-config >/dev/null 2>&1; then
	for m in $NEED; do
		pkg-config --exists "$m" || MISSING="$MISSING $m"
	done
fi
if [ -n "$MISSING" ]; then
	PKGS=$(for m in $MISSING; do pkgname "$m"; done | awk '!seen[$0]++' | tr '\n' ' ')
	echo "missing build dependencies:$MISSING" >&2
	case "$FAMILY" in
	debian) echo "install them with: sudo apt install $PKGS" >&2 ;;
	fedora) echo "install them with: sudo dnf install $PKGS" >&2 ;;
	arch) echo "install them with: sudo pacman -S $PKGS" >&2 ;;
	suse) echo "install them with: sudo zypper install $PKGS" >&2 ;;
	alpine) echo "install them with: sudo apk add $PKGS" >&2 ;;
	*) echo "install the development packages that provide these pkg-config modules" >&2 ;;
	esac
	echo "(X11=1 builds without the Wayland libraries, WAYLAND=1 without the X11 ones)" >&2
	exit 1
fi
PKG="openlog-$VERSION-linux-$ARCH"
OUT="build/$PKG"

rm -rf "$OUT"
mkdir -p "$OUT"

echo "building desktop app${TAGS:+ ($TAGS)}"
CGO_ENABLED=1 go build -trimpath -tags "$TAGS" -ldflags "-s -w" -o "$OUT/openlog-desktop" ./cmd/openlog-desktop

echo "building command line"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT/openlog" ./cmd/openlog

echo "building network server"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT/openlog-server" ./cmd/openlog-server
CGO_ENABLED=1 go build -trimpath -tags "$TAGS" -ldflags "-s -w" -o "$OUT/openlog-server-desktop" ./cmd/openlog-server-desktop

echo "collecting licences"
cp LICENSE "$OUT/LICENSE"
GOFLAGS="-tags=$TAGS" go run ./scripts/mklicenses -o "$OUT/THIRD_PARTY_LICENSES.txt" ./cmd/openlog-desktop ./cmd/openlog ./cmd/openlog-server ./cmd/openlog-server-desktop

echo "making icons"
for s in 64 128 256 512; do
	go run ./scripts/mkicon -size $s "$OUT/icon-$s.png"
done

cat > "$OUT/$ID.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=$NAME
GenericName=Contest logger
Comment=Ham radio contest logger
Exec=openlog-desktop
Icon=$ID
Terminal=false
Categories=Network;HamRadio;
Keywords=contest;logger;ham;radio;cabrillo;adif;
DESKTOP

cat > "$OUT/$ID.server.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=$NAME Server
GenericName=Contest log server
Comment=Multi-op network server for OpenLog
Exec=openlog-server-desktop
Icon=$ID
Terminal=false
Categories=Network;HamRadio;
Keywords=contest;logger;ham;radio;multi-op;network;server;
DESKTOP

# install.sh copies the bundle to PREFIX/lib/openlog and links the binaries
# into PREFIX/bin.
cat > "$OUT/install.sh" <<'INSTALL'
#!/bin/sh
# Installs OpenLog for this user (PREFIX=~/.local) or system-wide
# (sudo PREFIX=/usr/local ./install.sh). ./install.sh --uninstall removes it.
set -eu
cd "$(dirname "$0")"
ID="io.github.muumif.openlog"
PREFIX="${PREFIX:-$HOME/.local}"
LIB="$PREFIX/lib/openlog"
BIN="$PREFIX/bin"
APPS="$PREFIX/share/applications"
ICONS="$PREFIX/share/icons/hicolor"

refresh() {
	command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q "$APPS" || true
	command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q -t "$ICONS" || true
}

if [ "${1:-}" = --uninstall ]; then
	rm -rf "$LIB"
	rm -f "$BIN/openlog-desktop" "$BIN/openlog" "$BIN/openlog-server" "$BIN/openlog-server-desktop" "$APPS/$ID.desktop" "$APPS/$ID.server.desktop"
	for s in 64 128 256 512; do rm -f "$ICONS/${s}x$s/apps/$ID.png"; done
	refresh
	echo "removed OpenLog from $PREFIX (settings and logs are kept)"
	exit 0
fi

rm -rf "$LIB"
mkdir -p "$LIB" "$BIN" "$APPS"
cp openlog-desktop openlog openlog-server openlog-server-desktop LICENSE THIRD_PARTY_LICENSES.txt "$LIB/"
for b in openlog-desktop openlog openlog-server openlog-server-desktop; do
	ln -sf "$LIB/$b" "$BIN/$b"
done
sed "s|^Exec=.*|Exec=$BIN/openlog-desktop|" "$ID.desktop" > "$APPS/$ID.desktop"
sed "s|^Exec=.*|Exec=$BIN/openlog-server-desktop|" "$ID.server.desktop" > "$APPS/$ID.server.desktop"
for s in 64 128 256 512; do
	mkdir -p "$ICONS/${s}x$s/apps"
	cp "icon-$s.png" "$ICONS/${s}x$s/apps/$ID.png"
done
refresh
echo "installed OpenLog in $LIB; run openlog-desktop or pick OpenLog from the applications menu"
case ":$PATH:" in *":$BIN:"*) ;; *) echo "note: $BIN is not on PATH" ;; esac
INSTALL
chmod +x "$OUT/install.sh"

echo "built $OUT"

if [ "${TAR:-}" = 1 ]; then
	tar -C build -czf "build/$PKG.tar.gz" "$PKG"
	echo "built build/$PKG.tar.gz"
fi

# The .deb installs the bundle in /usr/lib/openlog, links the binaries
# into /usr/bin and adds the menu entry and icons; dpkg's triggers
# refresh the menu and icon caches. Depends lists the libraries the
# desktop app links and the ones GLFW loads at run time (X11, Wayland).
if [ "${DEB:-}" = 1 ]; then
	command -v dpkg-deb >/dev/null 2>&1 || { echo "DEB=1 needs dpkg-deb" >&2; exit 1; }
	DEBARCH="$(dpkg --print-architecture 2>/dev/null || echo "$ARCH")"
	ROOT="$(mktemp -d)"
	trap 'rm -rf "$ROOT"' EXIT
	mkdir -p "$ROOT/DEBIAN" "$ROOT/usr/lib/openlog" "$ROOT/usr/bin" "$ROOT/usr/share/applications" "$ROOT/usr/share/doc/openlog"
	cp "$OUT/openlog-desktop" "$OUT/openlog" "$OUT/openlog-server" "$OUT/openlog-server-desktop" "$OUT/LICENSE" "$OUT/THIRD_PARTY_LICENSES.txt" "$ROOT/usr/lib/openlog/"
	for b in openlog-desktop openlog openlog-server openlog-server-desktop; do
		ln -s "../lib/openlog/$b" "$ROOT/usr/bin/$b"
	done
	cp "$OUT/$ID.desktop" "$OUT/$ID.server.desktop" "$ROOT/usr/share/applications/"
	for s in 64 128 256 512; do
		mkdir -p "$ROOT/usr/share/icons/hicolor/${s}x$s/apps"
		cp "$OUT/icon-$s.png" "$ROOT/usr/share/icons/hicolor/${s}x$s/apps/$ID.png"
	done
	cat > "$ROOT/usr/share/doc/openlog/copyright" <<COPYRIGHT
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: OpenLog
Source: https://github.com/muumif/openlog

Files: *
Copyright: 2026 muumif
License: GPL-3.0-or-later
 On Debian systems the full text of the GNU General Public License
 version 3 is in /usr/share/common-licenses/GPL-3. The licences of the
 libraries linked into the programs are in
 /usr/lib/openlog/THIRD_PARTY_LICENSES.txt.
COPYRIGHT
	DEPENDS="libc6, libgl1, libegl1, libx11-6, libxext6, libxrandr2, libxxf86vm1, libxi6, libxcursor1, libxinerama1, libwayland-client0, libwayland-cursor0, libwayland-egl1, libxkbcommon0"
	# dpkg ranks 2.5.0-alpha1 above 2.5.0, but 2.5.0~alpha1 below it.
	DEBVERSION="$(echo "$VERSION" | sed 's/-/~/')"
	cat > "$ROOT/DEBIAN/control" <<CONTROL
Package: openlog
Version: $DEBVERSION
Architecture: $DEBARCH
Maintainer: ${MAINTAINER:-muumif <muumif@users.noreply.github.com>}
Installed-Size: $(du -sk "$ROOT/usr" | cut -f1)
Depends: $DEPENDS
Recommends: ffmpeg, pulseaudio-utils
Section: hamradio
Priority: optional
Homepage: https://github.com/muumif/openlog
Description: ham radio contest logger
 OpenLog logs ham radio contests: entry line with check partials, dupe
 and multiplier checking, live score, band map, DX cluster, CAT radio
 control, CW keying and Cabrillo/ADIF export. Run openlog-desktop, or
 openlog for the command line and browser interface. For multi-op
 stations, openlog-server (headless, web admin page) or
 openlog-server-desktop keeps the shared log, DX cluster spots and chat.
CONTROL
	DEBFILE="build/openlog_${VERSION}_$DEBARCH.deb"
	dpkg-deb --root-owner-group --build "$ROOT" "$DEBFILE" >/dev/null
	echo "built $DEBFILE"
fi
