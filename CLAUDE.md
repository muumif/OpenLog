# OpenLog

A ham radio contest logger in Go, inspired by DXLog.net, whose `.dxn`/`.dxl`
log files it can open. Contest rules are OpenLog's own YAML (`contests/`),
the band plan and cluster list are built in, and the country files
(country-files.com) and MASTER.SCP (supercheckpartial.com) are downloaded
(`internal/refdata`). Licence: GPL-3.0-or-later (`LICENSE`); contest
definitions CC BY 4.0 (`contests/LICENSE`).

- `docs/CONTEST-FILES.md` — contest files: lookup order, built-in list, engine key=value reference, YAML → engine keys. Keep it current when the engine reads a new key.
- `docs/FEATURES.md` — every feature with status (done / partial / not done + why). Keep it current.
- `docs/COMMANDS.md` — call-field commands and message placeholders, what each does. Keep it current.
- `docs/UI-DESIGN.md` — styling, fonts, colours and layout rules for new widgets, windows and dialogs. Follow it and keep it current.
- `docs/NETWORK.md` — multi-op network: server programs, protocol, ordering by server seq, files, ports, security limits. Keep it current when a message kind or sync rule changes.
- `README.md` — user-facing build and run instructions.

## Commands

```sh
go run ./cmd/openlog update -data data   # download country files + MASTER.SCP into ./data for tests; data/ is gitignored, never vendor it
go build ./... && go vet ./...
go test ./...                      # tests needing ./data skip when it is missing
OPENLOG_SCREENSHOTS=/some/dir go test ./internal/ui/desktop/   # saves chooser/log/settings PNGs
./scripts/build-macos-app.sh       # build/OpenLog.app with icon; no data files (DMG=1 for a .dmg)
./scripts/build-linux.sh           # on Linux: build/openlog-VERSION-linux-ARCH bundle + install.sh (TAR=1; DEB=1 for the .deb; X11=1 / WAYLAND=1 for one display server)
./scripts/build-windows.sh         # on Windows (Git Bash/MSYS2, MinGW-w64 + NSIS): build/OpenLog-VERSION-windows-amd64-setup.exe
./scripts/version.sh               # prints version.Number; the build scripts use it as VERSION
go build -o openlog ./cmd/openlog      # CLI + browser UI
go run ./cmd/openlog-server            # network server, headless (CGO off); admin page http://127.0.0.1:8074
go run ./cmd/openlog-server-desktop    # network server with a window
./openlog validate                   # all contest definitions must compile: "24 definitions checked, 0 with errors"
./openlog update                     # download the reference files now
go run ./scripts/mklicenses -o THIRD_PARTY_LICENSES.txt   # licences of everything linked (build scripts ship it)
./openlog version -check             # print the version, ask GitHub for a newer release
```

The linker warning `ignoring duplicate libraries: '-lobjc'` from Fyne is harmless.

## Layout

| Path | Role |
|---|---|
| `cmd/openlog-desktop` | native desktop app (Fyne) — the main front end |
| `cmd/openlog` | CLI (`contests new run score export import validate update`) and browser UI (`run`) |
| `cmd/openlog-server`, `cmd/openlog-server-desktop` | multi-op network server: headless with web admin page, and with a Fyne window; config `server.json` |
| `contests` | OpenLog's own contest definitions (`*.yaml`, CC BY 4.0, built in via go:embed); format in `docs/CONTEST-FORMAT.md`, overview in `docs/CONTEST-FILES.md` |
| `internal/app` | `Session` (open log + rules), `Station` (hardware/services), `Manager` (open/create/switch logs, settings, `Join` a server), `NetLink` (a station's link to the server, `.sync.json`), event `Bus` |
| `internal/contest`, `contest/expr` | contest definitions: YAML loader lowered into the key=value model (`yaml.go`, `lower.go`), expr-lang programs (`exprlang.go`), key=value engine model, predicates, .NET regex fallback, `_FX` expressions; `Library` (built-in + user YAML, aliases) |
| `internal/refdata` | downloads the country files and MASTER.SCP (missing: at start, blocking; older than a week: background) |
| `internal/band` | built-in band plan (`DefaultPlan`): segments, mode from frequency, default frequencies |
| `internal/scoring` | dupes, points, multipliers, summary, macro vars |
| `internal/logstore` | logs: `.opl`, and `.dxn`/`.dxl` opened as copies; same SQLite schema v7 |
| `internal/export` | Cabrillo, ADIF, text, CSV, EDI, summary (+ Cabrillo/ADIF import) |
| `internal/radio keyer so2r rotator antenna audio transport` | station hardware |
| `internal/cluster network livescore lookup stats solar calendar` | networking/services (`network`: multi-op protocol, `Conn`, handshake, discovery, N1MM broadcasts; `solar`: N0NBH solar-terrestrial feed, `Manager.Solar`; `calendar`: WA7BNM contest calendar RSS, `Manager.UpcomingContests`) |
| `internal/server` | network server engine: master log `Session`, journal (`.journal.jsonl`, seq/rev), stations, clusters, chat, serial numbers, `server.json` |
| `internal/version`, `internal/update` | `version.Number`, the one place the version is set; the update check (GitHub's latest release, semver compare), used through `Manager.CheckUpdate` |
| `internal/httpx`, `internal/fsutil` | shared HTTP GET/POST with timeout, status check and size limit (`httpx.Request`); atomic file writes and copies (temp file + rename) |
| `internal/geo`, `internal/worldmap` | locators, QRB, sun position (NOAA Solar Calculator algorithm) and terminator; world map / gray line renderer (per-pixel sun elevation) drawing embedded Natural Earth outlines (`earth.bin.gz`, rebuilt by `scripts/mkearth`) |
| `internal/ui/desktop` | Fyne UI: chooser, log view (`logview.go`), movable windows (`windows.go`), log/entry columns (`columns.go`, `logtable.go`, `entryline.go`), call-field commands (`commands.go`), panels, menus, dialogs, settings |
| `internal/ui/web` | browser UI: `Shell` (chooser/settings API) wraps `Server` (per-log API + /ws); static files embedded |
| `internal/ui/serverweb`, `internal/ui/serverdesktop` | the network server's web admin page and window; both only present `internal/server` |
| `internal/ui/icon` | app icon drawn in code (used by window and `scripts/mkicon`) |

Front ends only present; logging logic belongs in `internal/app` and below, so
the desktop and browser UIs stay in step. When a behaviour changes in one UI,
mirror it in the other (`internal/ui/web/static/app.js`).

## Versioning and releases

OpenLog follows semantic versioning. `version.Number`
(`internal/version/version.go`) is the only place the version is written:
`export.ProgramVersion`, the About dialog, exported files, the user
agent, the update check and every installer take it from there. Bump it
in the same change that warrants it, by what that change does for the
operator:

- **MAJOR** (1.x.x → 2.0.0): something that worked stops working or must
  be redone. A log, settings file or contest YAML that the previous
  version read is no longer read, or reads differently; a CLI command,
  flag or call-field command is removed or changes meaning; a
  file-format export changes in a way that breaks importers. (The log
  format itself never changes: `SchemaVersion` is not bumped.)
- **MINOR** (1.0.x → 1.1.0): something new, nothing broken. A new
  feature, window, menu item, setting, CLI command, call-field command,
  export format, supported radio/keyer/rotator, a new built-in contest
  definition, or new keys in the contest YAML format.
- **PATCH** (1.0.0 → 1.0.1): fixes only. Bug fixes, corrected scoring or
  rules in an existing contest definition, updated cluster list or band
  plan, performance, docs, build and packaging fixes, dependency updates.

Several changes before a release: the highest level wins, once (a fix
plus a feature since 1.0.0 is 1.1.0, not 1.1.1). Reset the lower numbers
when bumping a higher one. Refactors and test-only changes need no bump.
When unsure between two levels, say which and why in the reply.

A release is the tag `v<version.Number>` pushed to GitHub:
`.github/workflows/release.yml` tests, checks the tag matches
`version.Number`, builds the Windows `.exe` installer (NSIS,
`scripts/windows/openlog.nsi`), the Apple silicon `.dmg` and the `.deb`,
and publishes them as a GitHub release, which the update check
(`internal/update`, setting `check_updates`) offers to running programs.
A tag with a suffix (`v1.1.0-rc1`) is a pre-release the update check
skips. Only tag or push when asked.

## Conventions and gotchas

- **Stable layout.** Menus, shortcuts, captions and column order are what
  contest operators already know; don't move or rename them casually. Only
  list menu items that work. Contest `FIELD_*_VISIBLE` keys decide log columns.
- **Log files.** OpenLog writes `.opl` (`app.LogExt`, `app.LogPath`); opening a
  `.dxn`/`.dxl` (`app.IsForeignLog`) copies it to an `.opl` beside it
  (`Manager.Open`) and never writes the original. All three share one SQLite
  format, which must stay readable by programs that write `.dxn`/`.dxl`;
  never bump `SchemaVersion`. The header's
  `ContestName` is the contest's CONTESTNAME, not the file ID (`Library.Find`
  accepts both). `qsodata.rcvd` holds the received RST and exchange as
  `"599 004"` (`logstore/rcvd.go`); `qso.QSO` has them split.
- **No QSO without a band.** `Session.Log` returns `ErrNoBand`; without a radio the
  entry Freq comes from `Session.DefaultFreqKHz`, or a frequency typed in the call field + Enter.
- **Window layouts** go in the log's `formlayout` table under form ids 9001+
  (`layoutFormBase`); `SaveLayouts` replaces only the ids it writes, so
  other rows in the table survive. Each window passes a fixed id to `wm.add`; never
  renumber them (9001 was the old log window and is unused). The log block
  (last `log_fields.lines` QSOs + entry line) is docked bottom-left in the
  fixed background (`v.logArea`), not a window.
- **Keys.** Entry-line bindings live in `internal/ui/desktop/keys.go` (one
  table, also registered on the canvas for when nothing is focused); menu
  shortcuts in `menu.go`. Ctrl is the Control key on every OS;
  Cmd is only used for Mac conventions (Cmd+N/O/, and Cmd+1…7).
- **Contest definitions.** OpenLog's own (`contests/*.yaml`) are written from
  the sponsor's published rules, never transcribed from another logger's
  files, and are the only contest files loaded (built in, plus `contests/`
  beside the settings). `aliases:` keep logs whose header names the contest
  differently (`CQWW`, `ESLLKV` …) opening. A new YAML
  feature is lowered to existing engine keys in `lower.go`; document it in
  `docs/CONTEST-FORMAT.md`. Check rules with `TestDefinitionRules`.
- **Call-field commands** are one table, `app.Commands`
  (`internal/app/commands.go`): parser, in-program help and
  `docs/COMMANDS.md` (a test checks it lists every command) follow it. A
  letters-only word of 3+ characters is `CmdUnknown`, never a callsign.
  Message placeholders are `{name}` (`macro.Placeholders`), documented in
  the same file.
- **Periods.** `CONTEST_FIRST_HOUR=-1` means the contest starts at the hour of the
  first QSO; `CALC_FROM_TIME` periods stop at `CONTEST_LENGTH`/`PERIOD_LENGTH`.
- **Fyne threading.** UI changes from goroutines go through `fyne.Do`. Start
  goroutines/timers only via `UI.runLoop`, `UI.runTask`, `UI.runAfter`: Fyne's
  test driver runs `fyne.Do` inline, so tests swap these hooks to stay on one
  goroutine. Run desktop tests with `-race`.
- **Fyne specifics.** Create widgets before wiring callbacks that touch other
  widgets (`Select.SetSelected` fires `OnChanged` immediately). After changing a
  container's children inside a scroll, refresh the scroll, not just the
  container. Menu shortcuts need a modifier; plain keys (F1, F11, Enter, Space)
  are handled in `fieldEntry.TypedKey`/`TypedRune`, chords in `TypedShortcut`.
  On macOS, Option+letter also types a symbol — entry fields filter runes.
- **Data directory.** Settings live in `os.UserConfigDir()/openlog/settings.json`;
  the desktop app logs to `openlog.log` there. The data folder
  (`app.ResolveDataDir`) defaults to `data/` beside it (`-data` / the data_dir
  setting override; the old value "data" migrates to the default) and only
  holds downloaded files (`cty_wt_mod.dat`, `cty.dat`, `master.scp`). Missing
  files give empty databases and a `Data.MissingNote` warning, never an error.
- **Secrets never go in settings.json.** Passwords are kept in the system
  credential store (`internal/secret`, service "OpenLog"; `config/secrets.go`
  moves them in and out on Load/Save). A new password setting gets an account
  there and is blanked in `write`. Tests get an in-memory store automatically.
- **Browser UI security.** `Shell` rejects cross-origin requests and non-IP/localhost
  `Host` headers (`web.LocalRequest`, also used by the server's admin page); keep
  that when adding endpoints.
- **Multi-op network.** The server orders changes by its own sequence numbers
  (`seq`, a QSO's `rev`); never compare client clocks or `Timestamp`. Every
  change carries the `base` rev it was made from; a mismatch is a conflict.
  Frequencies travel as whole Hz (`network.HzOf`). The journal is a file beside
  the log, never a table (schema stays as is). `Session` hands out copies of
  QSOs; compare QSOs by ID or GUID, not by pointer.
- Style: small packages, doc comment on every exported identifier and on
  non-obvious unexported ones, table-driven tests against the real contest data
  where possible. `gofmt`, `go vet` clean.
- **Licence.** GPL-3.0-or-later. A new dependency must be GPL-3.0-compatible
  (MIT, BSD, ISC, Apache-2.0, MPL-2.0 …); its notice reaches the bundles
  through `scripts/mklicenses`. The notice the UIs show is
  `export.Copyright` / `export.LicenseNotice` (About dialog, CLI help) and the
  browser footer in `index.html`.
