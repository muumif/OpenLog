<img src="docs/openlog-icon.png" alt="OpenLog icon: O L in Morse code" width="128" align="right">

# OpenLog

A ham radio contest logger for Windows, macOS and Linux. It supports 39
contests out of the box ([contests/](contests/)), plus a general log for
everyday logging, and you can add your own contest definitions as YAML
files ([docs/CONTEST-FORMAT.md](docs/CONTEST-FORMAT.md)). It opens `.dxn`
and `.dxl` logs. What it can do: [docs/FEATURES.md](docs/FEATURES.md).

> **Beta software.** OpenLog is still in beta. Not every built-in contest
> has been tested in a real contest yet: check the score and the Cabrillo
> file against the sponsor's rules before you submit a log, and please
> report anything that is wrong on the
> [issues page](https://github.com/muumif/openlog/issues).

## Installing

Downloads for each release are on the
[releases page](https://github.com/muumif/openlog/releases/latest):

| System | File | |
|---|---|---|
| Windows 10/11 (64-bit) | `OpenLog-VERSION-windows-amd64-setup.exe` | Run it; OpenLog goes in Program Files with a Start menu entry. Uninstall from Installed apps. |
| Windows, without installing | `OpenLog-VERSION-windows-amd64-portable.zip` | Unpack it anywhere, such as a USB stick, and run `openlog-desktop.exe`. Settings are still kept in your Windows user folder (`%AppData%\openlog`), not beside the program. |
| macOS 11+ on Apple silicon | `OpenLog-VERSION-macos-arm64.dmg` | Open it and drag OpenLog (and OpenLog Server, for a multi-op station) to Applications. The apps are not notarized: the first time, right-click them and choose Open. |
| Debian 12+ / Ubuntu 22.04+ (amd64) | `openlog_VERSION_amd64.deb` | `sudo apt install ./openlog_VERSION_amd64.deb`; then `openlog-desktop` or OpenLog in the applications menu. |

Every download also carries the multi-op network server (below). To
build from source, see [CONTRIBUTING.md](CONTRIBUTING.md).

OpenLog checks at start whether a newer release is out (Settings →
General, "Check for a new version of OpenLog"; Help → Check for updates
asks at once). OpenLog
Server does the same, set in its Network tab. Settings
and logs are kept when you install over an older version.

On first start OpenLog downloads the country files
([country-files.com](https://www.country-files.com)) and the Super Check
Partial database ([supercheckpartial.com](https://www.supercheckpartial.com))
and asks for newer copies weekly, downloading only files that changed
(setting "Keep country files and call database up to date"). Until they
arrive it still logs, but countries, zones and check partials are unknown.

## Getting started

The desktop app opens the last log, or the log chooser: recent logs, Open,
New log, and the contest calendar. **Help → Keyboard and commands** lists
the shortcut keys and the commands typed in the call field
([docs/COMMANDS.md](docs/COMMANDS.md)). Radios, keyer, SO2R, rotator,
cluster, lookup and the rest are set up from the **Settings** menu;
[docs/RADIOS.md](docs/RADIOS.md) lists the hardware tested so far.

Logs are saved as `.opl` files. Opening a `.dxn` or `.dxl` log makes an
`.opl` copy beside it, so the original is never changed.

Your own contest files go in `contests/` beside the settings file
(`openlog/settings.json` in your user config folder); a file there with
the same id replaces the built-in one.

## Command line and browser UI

```sh
openlog contests wpx                 # list contests matching "wpx"
openlog new -contest cqww -call SM7IUN -grid JO65 -log cqww.opl
openlog run                          # browser UI at http://127.0.0.1:8073
openlog export -log cqww.opl -format cabrillo -o cqww.log
openlog update                       # get newer country files and call database now, if any
openlog version -check               # print the version, check for a newer one
```

The browser UI is useful for a second screen or a tablet; address it by
IP or `localhost`. Both front ends share the settings file. The QRZ.com /
HamQTH password is kept in the system keychain (entry "OpenLog"), not in
the file.

## Multi-op network server

A multi-op station runs one OpenLog server; every operating position runs
the desktop app and joins it. The server keeps the master log, hands out
serial numbers, connects to any number of DX clusters and passes their
spots on, and keeps the network chat. Each station keeps its own copy of
the log and goes on logging if the server goes away; the copies catch up
when it is back.

```sh
openlog-server-desktop                         # the server with a window
openlog-server new -contest CQWPX -call K1ABC  # or headless: create the master log
openlog-server                                 # serve it on TCP 9888; admin page http://127.0.0.1:8074
```

The headless server needs no cgo and runs on a Raspberry Pi. Its settings
(log, name, password, clusters, live score, backups) are made in its
window or admin page. Stations on the same network see the server in the
log chooser; **Connect to server…** takes an IP address. Use it on a
closed contest LAN only and never expose port 9888 to the internet:
protocol, ports and what the password does and does not protect are in
[docs/NETWORK.md](docs/NETWORK.md).

## Credits

Country files by Jim Reisert AD1C
([country-files.com](https://www.country-files.com)); call database from
[Super Check Partial](https://www.supercheckpartial.com); solar data by
N0NBH ([hamqsl.com](https://www.hamqsl.com)); contest calendar from WA7BNM
([contestcalendar.com](https://www.contestcalendar.com)); world map from
[Natural Earth](https://www.naturalearthdata.com) (public domain).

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
keep their own licences, shipped as `THIRD_PARTY_LICENSES.txt`.
