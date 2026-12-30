# Contributing to OpenLog

How to build, test and change OpenLog. For using it, see [README.md](README.md).

| Document | What it covers |
|---|---|
| [docs/FEATURES.md](docs/FEATURES.md) | what the logger can do, and what it can't yet |
| [docs/COMMANDS.md](docs/COMMANDS.md) | call-field commands and message placeholders |
| [docs/CONTEST-FORMAT.md](docs/CONTEST-FORMAT.md) | writing a contest definition (YAML) |
| [docs/CONTEST-FILES.md](docs/CONTEST-FILES.md) | where contest files are found, the built-in list, the engine keys YAML is lowered into |
| [docs/RADIOS.md](docs/RADIOS.md) | radios and station hardware tested, and what doesn't work with them |
| [docs/NETWORK.md](docs/NETWORK.md) | the multi-op server: protocol, ordering, files, ports, security |

## Building

Go 1.27.3 or later. The desktop app uses [Fyne](https://fyne.io), which
needs cgo:

- **macOS:** Xcode command line tools.
  `./scripts/build-macos-app.sh` builds `build/OpenLog.app` and
  `build/OpenLog Server.app` (`DMG=1` for the installer `.dmg`).
- **Windows:** in Git Bash or MSYS2, with MinGW-w64's gcc and windres and
  NSIS's `makensis` on PATH, `./scripts/build-windows.sh` builds
  `build/OpenLog-VERSION-windows-amd64-setup.exe` (`ZIP=1` also makes the
  portable `.zip`, which runs without installing). A plain `go build`
  needs `-ldflags -H=windowsgui`.
- **Linux:** a C compiler, pkg-config and the OpenGL, X11 and Wayland
  development packages. The script checks them and prints the install
  command for Debian/Ubuntu, Fedora, Arch, openSUSE and Alpine:

  ```sh
  sudo apt install gcc pkg-config libgl-dev libegl-dev xorg-dev libwayland-dev libxkbcommon-dev    # Debian/Ubuntu
  sudo dnf install gcc pkgconf-pkg-config libglvnd-devel libX11-devel libXext-devel libXrandr-devel libXxf86vm-devel \
                   libXi-devel libXcursor-devel libXinerama-devel wayland-devel libxkbcommon-devel  # Fedora
  sudo pacman -S gcc pkgconf libglvnd libx11 libxext libxrandr libxxf86vm libxi libxcursor libxinerama wayland libxkbcommon  # Arch
  ```

  ```sh
  ./scripts/build-linux.sh           # build/openlog-VERSION-linux-ARCH: programs, icons, .desktop entries
                                     # TAR=1 for a .tar.gz, DEB=1 for a .deb; X11=1 or WAYLAND=1 for one display server
  build/openlog-*-linux-*/install.sh # into ~/.local; PREFIX=/usr/local for all users; --uninstall
  ```

  The bundle also runs in place (`./openlog-desktop`). At run time Linux
  needs a Secret Service keyring (GNOME Keyring or KWallet), the `dialout`
  group (`uucp` on Arch) for serial ports, `aplay` for the voice keyer,
  and `ffmpeg` (with `ffplay`) for the recorder.

From the source tree:

```sh
go run ./cmd/openlog-desktop                 # desktop app
go build -o openlog ./cmd/openlog            # CLI
go run ./cmd/openlog-server                  # network server, headless (CGO off); admin page http://127.0.0.1:8074
go run ./cmd/openlog-server-desktop          # network server with a window
go build ./... && go vet ./...
./openlog validate                           # "41 definitions checked, 0 with errors"
go run ./scripts/mklicenses -o THIRD_PARTY_LICENSES.txt   # licences of everything linked (the build scripts ship it)
./scripts/version.sh                         # prints version.Number
```

The linker warning `ignoring duplicate libraries: '-lobjc'` from Fyne is
harmless.

## Tests

```sh
go run ./cmd/openlog update -data data   # country files + MASTER.SCP into ./data (gitignored; never commit it)
go test ./...                            # tests needing ./data skip without it
go test -race ./internal/ui/desktop/     # desktop tests drive the real windows with Fyne's test driver
OPENLOG_SCREENSHOTS=/some/dir go test ./internal/ui/desktop/   # save chooser/log/settings screenshots
go test -run XXX -bench . -benchtime 20x ./internal/server     # network benchmarks (run them alone)
```

Prefer table-driven tests against the real contest data.
`TestDefinitionRules` (`internal/app/rules_test.go`) checks hand-worked
QSOs against each contest's rules; `TestCommandsDocumented` checks that
[docs/COMMANDS.md](docs/COMMANDS.md) lists every command.

## Layout

Front ends only present. Logging logic belongs in `internal/app` and
below, where the CLI shares it and tests reach it without a window.

| Path | Role |
|---|---|
| `cmd/openlog-desktop` | native desktop app (Fyne), the main front end |
| `cmd/openlog` | CLI (`contests radios new score export import validate update version`) |
| `cmd/openlog-server`, `cmd/openlog-server-desktop` | multi-op network server: headless with a web admin page, and with a window; config `server.json` |
| `contests` | built-in contest definitions (`*.yaml`, CC BY 4.0, `go:embed`) |
| `internal/app` | `Session` (open log + rules), `Station` (hardware/services), `Manager` (open/create/switch logs, settings, `Join` a server), `NetLink` (a station's link to the server, `.sync.json`), `Commands`, event `Bus` |
| `internal/contest`, `contest/expr` | contest definitions: YAML loader lowered into the key=value engine model (`yaml.go`, `lower.go`), expr-lang programs (`exprlang.go`; `expr` holds their value types and environment), predicates, .NET regex fallback; `Library` (built-in + user YAML, aliases) |
| `internal/scoring` | dupes, validity, points, multipliers, summary, macro vars |
| `internal/qso`, `internal/macro` | the QSO type; function key messages and `{name}` placeholders |
| `internal/logstore` | log files: `.opl`, and `.dxn`/`.dxl` opened as copies; one SQLite schema (v7) |
| `internal/export` | Cabrillo, ADIF, text, CSV, EDI, summary; Cabrillo/ADIF import |
| `internal/cty`, `scp`, `prefill`, `band`, `refdata` | country files, check partials, prefill, built-in band plan (`DefaultPlan`), downloading the reference files |
| `internal/geo`, `internal/worldmap` | locators, QRB, sun position and terminator; the world map renderer (Natural Earth outlines in `earth.bin.gz`, rebuilt by `scripts/mkearth`) |
| `internal/radio`, `keyer`, `so2r`, `rotator`, `antenna`, `audio`, `transport` | station hardware |
| `internal/cluster`, `network`, `livescore`, `lookup`, `stats`, `solar`, `calendar` | DX cluster, multi-op protocol and N1MM broadcasts, live score, QRZ.com/HamQTH, statistics, solar data, contest calendar |
| `internal/server` | network server engine: master log, journal (`.journal.jsonl`, seq/rev), stations, clusters, chat, serial numbers |
| `internal/config`, `internal/secret` | `settings.json`; passwords in the system credential store |
| `internal/version`, `internal/update` | `version.Number`; the update check against GitHub's latest release |
| `internal/httpx`, `internal/fsutil` | HTTP with timeout, status check and size limit, and the cached feed (`Cache`) solar data and the contest calendar use; atomic file writes |
| `internal/ui/desktop` | Fyne UI: chooser, log view (`logview.go`), movable windows (`windows.go`), columns, entry line, call-field commands, menus (`menu.go`), keys (`keys.go`), dialogs, settings |
| `internal/ui/serverweb`, `internal/ui/serverdesktop` | the server's web admin page and window; both only present `internal/server` |
| `internal/ui/icon` | app icon drawn in code (window and `scripts/mkicon`); `docs/openlog-icon.png` is its 512-pixel render for the README (`go run ./scripts/mkicon -size 512 docs/openlog-icon.png`) |

## Versioning and releases

Semantic versioning. `version.Number` (`internal/version/version.go`) is
the only place the version is written; exports, the About dialog, the
user agent, the update check and the installers take it from there. Bump
it in the change that warrants it:

- **MAJOR:** something that worked stops working: a log, settings file or
  contest YAML is no longer read (or reads differently); a CLI command,
  flag or call-field command is removed or changes meaning; an export
  changes in a way that breaks importers.
- **MINOR:** something new, nothing broken: a feature, window, menu item,
  setting, command, export format, supported device, or new contest YAML
  keys.
- **PATCH:** fixes and data, nothing new in the program: bugs, a new
  built-in contest or corrected contest rules (using only keys that exist),
  cluster list or band plan updates, performance, docs, packaging,
  dependency updates.

Several changes before a release take the highest level once; reset the
lower numbers. Refactors and test-only changes need no bump.

A release is the tag `v<version.Number>` pushed to GitHub.
`.github/workflows/release.yml` tests, checks the tag matches
`version.Number`, builds the Windows installer
(`scripts/windows/openlog.nsi`) and portable `.zip`, the Apple silicon `.dmg` and the `.deb`,
and publishes them as a GitHub release. A tag with a suffix
(`v1.1.0-rc1`) is a pre-release, which the update check skips.
To have a version tested before its release, set `version.Number` to
`2.5.0-alpha1` (then `-alpha2` …) and push the tag `v2.5.0-alpha1`; drop
the suffix for the release, which the testers' update check then offers.
The release notes are the commits since the previous release, grouped by
their prefix (`feat:`, `docs:`, `fix:`, anything else under "Other
changes"); `./scripts/release-notes.sh v2.3.0` previews them. After
publishing, the workflow asks the website
([muumif/openlog_web](https://github.com/muumif/openlog_web)) to rebuild,
so its download buttons and release notes show the new version; that
needs the `WEBSITE_TOKEN` secret, a fine-grained token with Contents
read and write on openlog_web.

## Conventions

- **Style.** Small packages; a doc comment on every exported identifier
  and on non-obvious unexported ones; `gofmt` and `go vet` clean.
- **Stable layout.** Menus, shortcuts, captions and column order are what
  contest operators already know: don't move or rename them casually.
  Only list menu items that work. Contest `FIELD_*_VISIBLE` keys decide
  the log columns.
- **Log files.** OpenLog writes `.opl` (`app.LogExt`, `app.LogPath`);
  opening a `.dxn`/`.dxl` (`app.IsForeignLog`) copies it to an `.opl`
  beside it and never writes the original. All three share one SQLite
  format that must stay readable by programs writing `.dxn`/`.dxl`: never
  bump `SchemaVersion`. The header's `ContestName` is the contest's
  CONTESTNAME, not its file id (`Library.Find` accepts both).
  `qsodata.rcvd` holds the received RST and exchange as `"599 004"`
  (`logstore/rcvd.go`); `qso.QSO` has them split. Notes on QSOs are a
  CSV file beside the log (`logstore.NotesExt`), keyed by GUID and only
  added to, never a table in it.
- **No QSO without a band.** `Session.Log` returns `ErrNoBand`; without a
  radio the frequency comes from `Session.DefaultFreqKHz` or one typed in
  the call field.
- **Periods.** `CONTEST_FIRST_HOUR=-1` starts the contest at the hour of
  the first QSO; `CALC_FROM_TIME` periods stop at
  `CONTEST_LENGTH`/`PERIOD_LENGTH`.
- **Contest definitions** are written from the sponsor's published rules,
  never transcribed from another logger's files (ground rules in
  [CONTEST-FORMAT.md](docs/CONTEST-FORMAT.md)). A new YAML feature is
  lowered to engine keys in `lower.go` and documented in CONTEST-FORMAT.md;
  a new engine key goes in CONTEST-FILES.md.
- **Call-field commands** are one table, `app.Commands`: the parser, the
  in-program help and docs/COMMANDS.md follow it. A letters-only word of 3+
  characters is `CmdUnknown`, never a callsign. Message placeholders are
  `macro.Placeholders`.
- **Data directory.** Settings live in
  `os.UserConfigDir()/openlog/settings.json`; the desktop app logs to
  `openlog.log` there. The data folder (`app.ResolveDataDir`, default
  `data/` beside it) only holds downloaded files. Missing files give empty
  databases and a `Data.MissingNote` warning, never an error.
- **Settings dialog.** The desktop app draws it from `app.SettingsLayout`
  (pages, sections, labels, choices, hiding rules). A new setting gets a place there, or in
  `SettingsUnlisted` when a window keeps it in its own right-click menu;
  `TestSettingsLayoutComplete` fails otherwise. The contest and station
  dialog follows `app.StationLayout` the same way.
- **Secrets never go in settings.json.** Passwords live in the system
  credential store (`internal/secret`, service "OpenLog";
  `config/secrets.go` moves them on Load/Save). A new password setting
  gets an account there and is blanked in `write`. Tests get an in-memory
  store.
- **Admin page security.** The server's web admin page rejects
  cross-origin requests and `Host` headers that are not an IP or
  `localhost` (`serverweb.localRequest`). Keep that for new endpoints.
- **Multi-op network.** The server orders changes by its own sequence
  numbers (`seq`, a QSO's `rev`); never compare client clocks or
  `Timestamp`. Every change carries the `base` rev it was made from.
  Frequencies travel as whole Hz (`network.HzOf`). The journal is a file
  beside the log, never a table. `Session` hands out copies of QSOs:
  compare by ID or GUID, not by pointer. Details: [NETWORK.md](docs/NETWORK.md).
- **Licence.** GPL-3.0-or-later. A new dependency must be compatible (MIT,
  BSD, ISC, Apache-2.0, MPL-2.0 …); `scripts/mklicenses` carries its
  notice into the bundles. The notice the UIs show is `export.Copyright` /
  `export.LicenseNotice` and the admin page footer
  (`internal/ui/serverweb/static/index.html`).

## Desktop UI

- **Threading.** UI changes from goroutines go through `fyne.Do`. Start
  goroutines and timers only through `UI.runLoop`, `UI.runTask` or
  `UI.runAfter`: tests swap these hooks to stay on one goroutine. Coalesce
  bursts (typing, resizing) with `v.later(key, fn)`; drop results
  overtaken by newer requests.
- **Fyne quirks.** Create widgets before wiring callbacks that touch other
  widgets (`Select.SetSelected` fires `OnChanged` at once). After changing
  a container's children inside a scroll, refresh the scroll. A right-click
  reaches only the deepest widget under the mouse that takes input, so the
  widgets the operator clicks must implement `TappedSecondary` themselves;
  test with `clickTarget` (`desktop_test.go`).
- **Keys.** Every shortcut is an action in one table, `keyActions` in
  `keys.go`: its id (the name in settings.json `keys`; never rename one),
  menu, label and default keys. Menu items with keys are made with
  `u.bound(id, …)`; the help and Settings → Keyboard follow the table,
  and the operator's keys replace the defaults. Entry-line actions are
  also registered on the canvas for when nothing is focused. Shortcuts
  need a modifier; plain keys (F1, F11, Enter,
  Space) are handled in `fieldEntry.TypedKey`/`TypedRune`. Ctrl is the
  Control key on every OS; Cmd only for Mac conventions (Cmd+N/O/, and
  Cmd+1…7). On macOS Option+letter types a symbol, so entry fields filter
  runes.
- **Focus.** Typing goes to the call field: after a click, menu choice or
  dialog, focus returns there (`v.entry.focusCall()`).
- **Colours.** Take them from the theme (`openLogTheme`, `theme.go`) or a
  widget `Importance`, at most one `HighImportance` button per dialog.
  The few fixed colours operators recognise (check windows, dupe row,
  world map, chart series) are named variables next to their widget: reuse
  them, don't add near copies.
- **Text.** Monospace for calls, frequencies, the log and anything in
  columns; bold monospace for callsigns. Captions in sentence case; items
  that open a dialog end with "…". Times UTC, frequencies in kHz with one
  decimal, distances in km.
- **Windows.** A new panel is an inner window: a `win…` id in `windows.go`,
  `v.wm.add` with the next free layout id (stored in the log's
  `formlayout` table as 9000 + id; never renumber or reuse one), a default
  place clear of the log block at the bottom left, a View menu item. It
  does no work while closed. Its options go in a right-click menu with
  check marks, saved in settings.
- **Right-click menus** (`menus.go`) follow one order: what was clicked
  (a QSO, call or spot), the window's options, its actions, its settings
  page. They reuse the main menus' actions and wording. The window's
  buttons, rows and cells open the menu themselves (`menuButton`,
  `menuArea`, `menuRow`, `tapCell.popup`); `TestWindowMenus` right-clicks
  each window.
- **Dialogs.** Cancel on the left, the confirm action on the right with a
  verb ("Save", "Create"). Size for the content, about 360–960 wide.
- **Server UIs.** The server window and its web admin page have the same
  tabs, fields and wording: a change to one goes in the other.
