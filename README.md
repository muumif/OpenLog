# OpenLog

A ham radio contest logger written in Go. Contest rules are data-driven.
A general log for everyday logging (any band and mode, no dupes, name
and comment) and OpenLog's own definitions for 23 contests (CQ WW, CQ WPX, ARRL DX, IARU
HF, EU HF, SAC, NRAU-Baltic, CQ WW/WPX RTTY, CQ 160, CWT, WAG, OK-OM, SP DX,
YOTA, IOTA, WW Digi, Stew Perry, WAE, ES-LL-KV, ES Käsivõti, 9A DX) are built in
(`contests/*.yaml`, CC BY 4.0; format in `docs/CONTEST-FORMAT.md`, overview
in `docs/CONTEST-FILES.md`); your own YAML files go in `contests/` beside
the settings file. The band plan is built in too.

The reference data is downloaded, not part of this repository: the
country files by AD1C from [country-files.com](https://www.country-files.com)
(`cty_wt_mod.dat`, `cty.dat`) and the Super Check Partial call database
from [supercheckpartial.com](https://www.supercheckpartial.com)
(`MASTER.SCP`). The programs download them into `data/` beside the
settings file when they are missing (first start) and refresh copies older
than a week in the background; `openlog update` downloads them at once.
Without them OpenLog still runs, but countries, zones and check partials
are unknown until they arrive.

### Installing

Installers for each release are on the
[releases page](https://github.com/muumif/openlog/releases/latest):

| System | File | |
|---|---|---|
| Windows 10/11 (64-bit) | `OpenLog-VERSION-windows-amd64-setup.exe` | Run it; OpenLog goes in Program Files with a Start menu entry. Uninstall from Installed apps. |
| macOS 11+ on Apple silicon | `OpenLog-VERSION-macos-arm64.dmg` | Open it and drag OpenLog (and OpenLog Server, for a multi-op station) to Applications. The apps are not notarized: the first time, right-click them and choose Open. |
| Debian 12+ / Ubuntu 22.04+ (amd64) | `openlog_VERSION_amd64.deb` | `sudo apt install ./openlog_VERSION_amd64.deb`; then `openlog-desktop` or OpenLog in the applications menu. |

Every installer also carries the multi-op network server (OpenLog
Server, `openlog-server` / `openlog-server-desktop`; see below).

OpenLog checks at start whether a newer release is out (setting "Check
for updates at start"; Help → Check for updates asks at once) and links
to its download page. Settings and logs are kept when you install a newer
version over an older one. `openlog version` prints the version.

### Desktop application

A native application built with [Fyne](https://fyne.io) (no browser or web
view). It opens the last log, or a log chooser with recent logs, Open and
New log.

```sh
./scripts/build-macos-app.sh       # build/OpenLog.app and build/OpenLog Server.app (DMG=1 for the installer .dmg)
open "build/OpenLog.app"

go run ./cmd/openlog-desktop         # or run it from the source tree
```

Fyne needs cgo: Xcode command line tools on macOS; on Windows a gcc
toolchain (build with `-ldflags -H=windowsgui`); on Linux a C compiler,
pkg-config and the OpenGL, X11 and Wayland development packages (below).

On Windows, `./scripts/build-windows.sh` (in Git Bash or MSYS2, with
MinGW-w64's gcc and windres and NSIS's `makensis` on PATH) builds the
installer `build/OpenLog-VERSION-windows-amd64-setup.exe`.

On Linux (Go 1.27.3+), the desktop app is built for X11 and Wayland
together and needs these packages (the script checks them first and
prints the install command for the missing ones on Debian/Ubuntu, Fedora,
Arch, openSUSE and Alpine):

```sh
sudo apt install gcc pkg-config libgl-dev libegl-dev xorg-dev libwayland-dev libxkbcommon-dev    # Debian/Ubuntu
sudo dnf install gcc pkgconf-pkg-config libglvnd-devel libX11-devel libXext-devel libXrandr-devel libXxf86vm-devel \
                 libXi-devel libXcursor-devel libXinerama-devel wayland-devel libxkbcommon-devel  # Fedora
sudo pacman -S gcc pkgconf libglvnd libx11 libxext libxrandr libxxf86vm libxi libxcursor libxinerama wayland libxkbcommon  # Arch
```

```sh
./scripts/build-linux.sh           # build/openlog-VERSION-linux-ARCH: the programs, icons, .desktop entries
                                   # TAR=1 for a .tar.gz, DEB=1 for a .deb; X11=1 or WAYLAND=1 to build for one only
build/openlog-*-linux-*/install.sh # into ~/.local (bin, applications menu); PREFIX=/usr/local for all users
build/openlog-*-linux-*/install.sh --uninstall
```

The bundle also runs in place (`./openlog-desktop`). Linux needs a Secret Service keyring
(GNOME Keyring or KWallet) for the lookup password, the `dialout` group
(`uucp` on Arch) for serial ports, and `aplay` / `sox` or `ffmpeg` for the
voice keyer and recorder.

The menu bar has Log, QSO, Radio, Keyer, Spots, Team, View, Settings and
Help; **Help → Keyboard and commands** lists the shortcut keys and the
commands typed in the call field ([docs/COMMANDS.md](docs/COMMANDS.md)).
Hardware and services (radios, keyer, SO2R, rotator, antenna, cluster,
network, lookup, live score, backups, voice keyer) are set from the
**Settings** menu. Changes restart
the station immediately.

Logs are saved as `.opl` files, the same SQLite format as `.dxn` logs.
Opening a `.dxn` (or the older `.dxl`) log makes an `.opl` copy of it in
the same folder and opens that, so the original stays unchanged; opening
the same file again reopens that copy.

### Command line and browser UI

```sh
go build -o openlog ./cmd/openlog
./openlog contests wpx
./openlog new -contest cqww -call SM7IUN -grid JO65 -log cqww.opl
./openlog run                        # browser UI at http://127.0.0.1:8073
./openlog export -log cqww.opl -format cabrillo -o cqww.log
./openlog update                     # download the country files and call database now
```

The browser UI is useful for a second screen or a tablet at a multi-op
station; address it by IP or `localhost`. Both front ends share the
settings file in the user config directory (`openlog/settings.json`); see
`internal/config/config.go` for every option. The QRZ.com / HamQTH password
is kept in the system keychain (macOS Keychain, Windows Credential Manager,
Secret Service on Linux; entry "OpenLog"), not in the file; one left there
by an older version is moved on the next start. QRZ.com / HamQTH answers are
saved beside it in `lookup-cache.db` for all logs; delete the file to
forget them.

### Multi-op network server

A multi-op station runs one OpenLog server; every operating position
runs the desktop app and joins it. The server keeps the master log,
hands out serial numbers, connects to any number of DX clusters at once
and passes their spots on, and keeps the network chat. Each station
keeps its own copy of the log and goes on logging if the server goes
away; the copies catch up when it is back.

```sh
go run ./cmd/openlog-server-desktop                 # the server with a window
go build -o openlog-server ./cmd/openlog-server     # or headless (no cgo; runs on a Raspberry Pi too)
./openlog-server new -contest CQWPX -call K1ABC     # create the master log
./openlog-server                                    # serve it on TCP 9888; admin page http://127.0.0.1:8074
```

The server's settings (log, listen address, name, password, clusters,
live score, backups) are made in its window or admin page and kept in
`openlog/server.json` beside the logger's settings; the password goes in
the system keychain. Stations on the same network see the server above
"Open a log" in the log chooser; **Connect to server…** takes an IP
address. Protocol, ports, files and what the password does and does not
protect: [docs/NETWORK.md](docs/NETWORK.md). Use it on a closed contest
LAN only; never expose port 9888 to the internet.

## Layout

| Package | Responsibility |
|---|---|
| `cmd/openlog-desktop` | desktop application entry point |
| `cmd/openlog` | command line and browser UI entry point |
| `cmd/openlog-server`, `cmd/openlog-server-desktop` | multi-op network server: headless with a web admin page, and with a window |
| `internal/app` | logging session, station, log manager (open/new/switch), events |
| `internal/contest` | contest definitions (YAML) and the engine's key=value model, predicates, .NET-compatible regex |
| `internal/contest/expr` | `_FX` expression language |
| `internal/scoring` | dupes, validity, points, multipliers, summary |
| `internal/logstore` | log files: OpenLog `.opl`, same SQLite format as `.dxn`/`.dxl` |
| `internal/export` | Cabrillo, ADIF, text, CSV, EDI, summary |
| `internal/cty`, `geo`, `band`, `scp`, `prefill`, `refdata` | reference data: country files, locators, built-in band plan, call database, downloads |
| `internal/radio`, `keyer`, `so2r`, `rotator`, `antenna`, `audio`, `transport` | station hardware |
| `internal/cluster`, `network`, `livescore`, `lookup`, `update` | networking and online services, update check |
| `internal/stats` | rate, hourly and operator statistics, off time |
| `internal/ui/desktop` | native desktop UI (Fyne): log chooser, logging window, dialogs, settings |
| `internal/ui/web` | browser UI (embedded) and JSON/WebSocket API |
| `internal/server` | network server engine: master log, journal, stations, clusters, chat, serial numbers |
| `internal/ui/serverweb`, `internal/ui/serverdesktop` | the server's web admin page and window |
| `internal/ui/icon` | application icon, drawn in code |
| `internal/version` | the version number (`version.Number`) |

`docs/FEATURES.md` lists the features with their status.

## Tests

```sh
go test ./...
```

Tests that need the country files skip when `./data` has none; download them
there with `go run ./cmd/openlog update -data data`.
The desktop UI test drives the real windows with Fyne's test driver; set
`OPENLOG_SCREENSHOTS=dir` to save screenshots of them.

## Credits

The world map is drawn from [Natural Earth](https://www.naturalearthdata.com)
outlines (public domain), packed by `scripts/mkearth`. Country files by Jim
Reisert AD1C ([country-files.com](https://www.country-files.com)); call
database from [Super Check Partial](https://www.supercheckpartial.com);
solar data by N0NBH ([hamqsl.com](https://www.hamqsl.com)); the contest
calendar on the start screen from the WA7BNM Contest Calendar
([contestcalendar.com](https://www.contestcalendar.com)).

## License

Copyright (C) 2026 muumif.

OpenLog is free software: you can redistribute it and/or modify it under
the terms of the GNU General Public License as published by the Free
Software Foundation, either version 3 of the License, or (at your option)
any later version. It is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See [LICENSE](LICENSE).

The contest definitions in `contests/` are licensed under CC BY 4.0
([contests/LICENSE](contests/LICENSE)). The libraries OpenLog is built with
keep their own licences; `go run ./scripts/mklicenses` lists them, and the
macOS app and Linux bundle ship them as `THIRD_PARTY_LICENSES.txt`.
