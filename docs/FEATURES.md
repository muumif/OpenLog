# OpenLog features

Every feature of OpenLog with its status.

Status: **done** = implemented and tested · **partial** = core behaviour
implemented, some options missing · **not done** = not implemented, with the reason.

## Logging core

| Feature | Go package | Status | Notes |
|---|---|---|---|
| Log file, SQLite schema v7 + migrations | `internal/logstore`, `internal/app` | done | Same tables/columns; .NET binary GUIDs and ISO dates read and written. OpenLog saves `.opl` files; a `.dxn`/`.dxl` log (same format) is opened as an `.opl` copy beside it. |
| Contest engine (key=value model, ~150 keys) | `internal/contest` | done | The model YAML definitions are lowered into; all 24 compile (`openlog validate`). |
| General log (everyday logging, not a contest) | `contests/general.yaml`, `internal/contest` (`general: true`), `internal/app`, desktop and browser UIs | done | "General log" is first in every contest list (log chooser, server window, browser UI, admin page); the new-log form then leaves out sent exchange, category, power, assisted and band. Every band and mode, no dupes: the entry line shows "WORKED BEFORE 2×, last … band mode" instead. Fields: Name (upper case, copied from the last QSO with the call) and Comment (free text kept as typed; Space and + are typed in it). One point per QSO, so the summary and rate count QSOs. ADIF export writes NAME and COMMENT and leaves out SRX_STRING, STX and CONTEST_ID; ADIF import from other loggers reads NAME and COMMENT back. Works on a network server too. Not done: filling the name from QRZ.com / HamQTH, QSL tracking. |
| OpenLog's own contest definitions (YAML, format 1, CC BY 4.0) | `contests/`, `internal/contest` (`yaml.go`, `lower.go`, `exprlang.go`) | partial | Built into the program; written from the sponsors' rules (23): CQ WW, CQ WPX, ARRL DX, IARU HF, EU HF Championship, SAC, NRAU-Baltic, CQ WW RTTY, CQ WPX RTTY, CQ 160, CWT, WAG, OK-OM DX, SP DX, YOTA, IOTA, WW Digi, Stew Perry, WAE (CW/SSB), WAE RTTY (QSOs only: QTCs not supported yet), ES-LL-KV, ES Käsivõtmevõistlus, 9A DX Contest. Your own YAML files go in `contests/` beside the settings file and replace a built-in one with the same id, name or alias. `aliases` keep logs naming the contest differently (CQWW, ESLLKV …) opening. Expressions in the expr language (expr-lang/expr). `TestDefinitionRules` checks hand-worked QSOs against the rules. Not in format 1: check windows, DB_FILE columns, QTC, multi-single rules, EDI keys, distance tables, categories. See docs/CONTEST-FORMAT.md. |
| Predicates `[!]SOURCE/DEST/CONFIG->FIELD:regex`, field comparison, `FX(...)` | `internal/contest` | done | .NET regex fallback via regexp2. |
| `*_FX` expressions and `Helpers.*` | `internal/contest/expr`, `internal/scoring/helpers.go` | partial | String methods, If/Floor/Log10…; Helpers reconstructed from usage (GetOblast is pass-through). |
| Dupe rules (DOUBLE_QSO all variants, minute difference, day, period) | `internal/scoring` | done | The entry line turns red while the call typed is a dupe (desktop and browser). |
| Multipliers MULT1-3 (DXCC, WPX, zones, CUSTOM lists, FIELD, FX, HQ, PFX_AREA, CALLSIGN, CONT), COUNT scopes, EXCEPTION, REPEAT, BAND_BONUS, MULTIPLIER weights, BONUS, ADD_DXCC | `internal/scoring` | done | |
| Points: POINTS_FIELD_BAND_MODE, POINTS_CALC_F, QRB, QRB+CALCF, FROM_TABLE, band bonus | `internal/scoring` | done | RAEM uses the generic calculator (approximation). |
| Score summary BY_BAND/MODE/PERIOD, SCORE_TOTAL_FX, MULT_SUM | `internal/scoring/summary.go` | done | |
| Exchange field rules: type, mandatory, numeric, RGX check, FORMAT_FX, COPY | `internal/scoring`, `internal/app` | done | CHECK_FORMAT_FX compiled; used for validation only. |
| Periods (PERIOD_*), QSO_NUMBER serial rules, INITIAL_SERIAL_NUMBER | `internal/app` | done | CONTEST_FIRST_HOUR=-1 starts at the hour of the first QSO; CALC_FROM_TIME periods stop at CONTEST_LENGTH. |
| RST sent and received | `internal/qso`, `internal/logstore` | done | The received RST and exchange share the `rcvd` column ("599 004") as the file format requires; OpenLog splits them on read and joins them on write. Received RST goes to Cabrillo RCVD1, ADIF RST_RCVD, EDI and text exports. Logs from earlier OpenLog builds (separate `rstrcvd` column) are converted on open. |
| Key=value contest files (`*.txt`) | — | not done | Dropped on purpose: OpenLog loads only its own YAML definitions. A contest without a YAML definition is not offered. |
| Country files CTY.DAT / WAE / ARRL list, exact calls, portable calls | `internal/cty`, `internal/refdata` | done | Downloaded from country-files.com (`cty_wt_mod.dat` CQ/WAE list, `cty.dat` ARRL list) into `data/` beside the settings when missing, refreshed weekly in the background; `openlog update` downloads now. |
| WPX prefix, Maidenhead, QRB, bearing, sunrise/sunset | `internal/cty`, `internal/geo` | done | |
| Band plan / mode from frequency, default frequencies | `internal/band` | done | Built in (`band.DefaultPlan`, IARU-style segments and per-mode default frequencies) Band plan editor UI not done. |
| Super Check Partial, N+1, in-log partials | `internal/scp`, `internal/app`, `internal/refdata` | done | MASTER.SCP downloaded from supercheckpartial.com with the country files. SCP upload not done. |
| Prefill from earlier QSOs in the log | `internal/prefill` | done | |
| Call history DBs (DB_FILE), RGX guess, DB_SCP_FROM_EXCHANGE, frequency warning files (WARNING_FILE), points tables (FROM_TABLE) | `internal/prefill`, `internal/scoring` | not done | The engine code exists, but these need data files OpenLog does not load; no YAML field uses them yet. |
| Function key messages, run/S&P sets, macros | `internal/macro`, `internal/app` | done | Per-contest default-message database (DefMsgs.sdb) is replaced by log-stored overrides. |
| ESM (Enter Sends Message), Space field jump, Ctrl/Alt-W wipe, Esc | `internal/ui/desktop/keys.go`, `internal/ui/web` | done | ESM: no call → CQ (F1, running). A call whose exchange has not gone out → fill the reports, send call + exchange (Ins; S&P: F4) and move to the first empty exchange field (Name in the general log); Space filling the report does not skip this. A mandatory field still empty → send it again. Everything there → TU (+; S&P: F2) and log. {f1}…{f12} in a message send that key's message (+ is "{f3}{log}" in the general log). Desktop keys: F1–F7, Shift+F1–F7 edit, Ins, +/=, Ctrl+Enter, Ctrl+W/Alt+W/F11 wipe, Ctrl+Z restore, Ctrl+A add to band map, Up/Down/PgUp/PgDn/Ctrl+Home/End log scroll. Mac: Cmd+1…7 for F1…F7, ; for Ins, Cmd+N/O/, for new/open/settings. CW speed is Alt+F9/F10 (PgUp/PgDn scroll the log). |
| Edit / delete QSO, delete all, re-score | `internal/app`, UI | done | Desktop: Up/Down (or a click) moves into the log and edits the QSO in the entry line, Enter saves, Esc cancels; double-click / Alt+F opens the full edit window. |
| Read-only log | `internal/app` | partial | Flag only, no password. |
| Auto backup | `internal/app` | done | |
| Skeds, multiplier plan, window layouts (tables) | `internal/logstore` | partial | Storage API done; no UI windows. |
| QTC (WAE) storage | `internal/logstore` | partial | Storage done; QTC send/receive windows not done. |

## Import / export

| Feature | Go package | Status |
|---|---|---|
| Cabrillo 3.0 export with CABRILLO_LINE templates, categories, X-QSO, best QRB soapbox | `internal/export` | done |
| Cabrillo import | `internal/export` | done |
| ADIF 3.1.5 export with ADIF_KEYS and APP_OPENLOG_* fields; ADIF import (incl. N1MM fields) | `internal/export` | done |
| Tab-delimited text and CSV export | `internal/export` | done |
| EDI / REG1TEST export | `internal/export` | partial | One band per file; EDI import not done. |
| Summary text | `internal/export` | done |
| LGS / OBF / XDT formats | — | not done | Proprietary/legacy formats with no public spec in the artifact. |
| Statistics import | — | not done | |

## Station hardware

| Feature | Go package | Status | Notes |
|---|---|---|---|
| Serial / TCP / UDP ports | `internal/transport` | done | Named pipes not done (Windows-only). |
| CAT: Kenwood, Elecraft, Flex, Expert, ELAD, QRP Labs, TenTec, Xiegu (Kenwood dialect) | `internal/radio` | done | 119 models in the registry. |
| CAT: modern Yaesu ASCII; legacy Yaesu 5-byte binary | `internal/radio` | done | 9-digit frequencies (FTDX101, FTDX10, FT-991, FT-891, FT-710, FTX-1) or 8 (FTDX5000, FTDX3000, FTDX1200, FTDX9000, FT-2000, FT-950, FT-450D). Settings → Radio has the serial settings: baud rate, data bits, stop bits, parity, RTS and DTR (on, off, or the model's default). Left at default, the rate is the one in the port (`serial:dev:rate`), else the radio's factory rate (4800 for Yaesu, 9600 otherwise), and RTS is raised for Yaesu radios' "CAT RTS" menu (on by default). A radio that has not answered after 5 s gives a warning. |
| CAT: Icom CI-V | `internal/radio` | done | Factory default address per model (override in settings). CI-V is half-duplex: commands go one at a time, each after the radio's answer (or 150 ms), since a command sent while the radio echoes or answers is lost. The optional queries (unselected VFO 0x25, split 0x0F, TX state 0x1C) are probed at run time and kept when the radio answers; VFO B is tuned with 0x25 once the radio has answered it. |
| CAT: TCI (Expert / Thetis / AetherSDR) over WebSocket | `internal/radio` | done | TCI audio streaming not done. |
| OmniRig | — | not done | Windows COM server. |
| CAT CW (KY / KM / CI-V 0x17 / TCI) | `internal/radio`, `internal/keyer` | done | Keyer type `cat` sends through radio 1; the Keyer settings then hide port, PTT and paddle. Icom: the keyer speed follows OpenLog's WPM (0x14 0x0C, set at start and on every change) and Esc stops the message on the radio (0x17 0xFF). Other radios send at their own KEY SPEED and Esc only stops OpenLog waiting. TODO: check Yaesu (KS speed, stopping KM/KY) and Kenwood on real radios, then add them (`radio.CWController`). |
| WinKeyer v2/v3 | `internal/keyer` | done | |
| Serial DTR/RTS CW + PTT | `internal/keyer` | done | Software timing; LPT port not done. |
| CW speed changes `++`/`--` in messages, PgUp/PgDn | `internal/keyer`, UI | done | |
| SO2R: OTRSP | `internal/so2r` | done | microHAM, EZMaster, MOAS, LPT not done (proprietary/Windows). |
| Rotator: PSTRotator UDP, GS-232 | `internal/rotator` | done | EA4TX ARSWIN not done. |
| Antenna server client (`<CHA>`, `<SWA>`, `<ILOCK>`…) | `internal/antenna` | partial | Protocol reconstructed from strings; message fields are inferred. |
| DVK (voice keyer) | `internal/audio` | done | Plays F1.wav… with an external player. |
| Contest recorder with per-QSO position | `internal/audio` | partial | Records with an external command; QSO tagging API exists, not wired to Log(). |
| Piper TTS, MIDI controllers, RawInput keyboards, mixer control | — | not done | Platform audio/HID APIs. |
| Spectrum sources (SDRplay, SpyServer, ExtIO, Flex, Icom, K4, TCI) and waterfall | — | not done | Needs DSP + device SDKs. |
| MMTTY / GRITTY / MMVARI RTTY panels | — | not done | Windows ActiveX/external programs. |

## Networking and online services

| Feature | Go package | Status | Notes |
|---|---|---|---|
| DX cluster telnet, login, commands, spot parsing, skimmer SNR/WPM | `internal/cluster` | done | |
| Cluster connection list | `internal/cluster` | done | Built-in list (`cluster.Nodes`: RBN CW/RTTY and FT8/FT4, VE7CC, W3LPL, NC7J, K1TTT) instead of dxclist.txt; any other node as host:port. |
| Band map: aging, dupe/mult colouring, next/previous spot, sorting | `internal/cluster` | done | Right-click → Sort by: frequency, time (newest first), multipliers first (then needed, dupes, invalid), callsign, mode, times spotted; ties by frequency. Saved as `cluster.sort`; also for a networked station. |
| Spot filter by mode (CW, Phone, RTTY, Digital) | `internal/cluster`, `internal/server`, `internal/ui/*` | done | Mode from the spot comment's mode word, otherwise the band plan (`cluster.SpotMode`). A station of its own: right-click the band map (setting `cluster.hide_modes`); hidden spots are kept and come back when their mode is shown again. On a network server: the Clusters tab's settings menu (server window and admin page, `hide_spot_modes`) decides which spots reach the stations, and a networked station's band map menu says so. |
| Self-spot rule (SELF_SPOT_ALLOWED) | `internal/app` | done | Per-mode/period variants not done. |
| Multi-op network server (separate programs) | `internal/server`, `cmd/openlog-server` (headless, web admin page `internal/ui/serverweb`), `cmd/openlog-server-desktop` (window, `internal/ui/serverdesktop`) | done | Keeps the master log, the change journal (`<log>.journal.jsonl`) and the chat (`<log>.chat.jsonl`); configured in `server.json` (password in the credential store). Details in [NETWORK.md](NETWORK.md). |
| Multi-op QSO sync: adds, edits, deletes, offline logging, catch-up | `internal/network`, `internal/app` (`NetLink`, `Manager.Join`) | done | The server orders changes with sequence numbers, never client clocks. A station keeps a local copy (`<log folder>/network/*.opl` + `.sync.json`), logs while offline, and on reconnect asks for the changes since the last one it saw and sends its own. Edits made from an old copy come back as conflicts (Network window, Re-apply). `SYNCALL` runs the full digest repair. Frequencies travel as whole Hz. |
| LAN discovery, connect by address, password | `internal/network`, desktop chooser | done | UDP probe on 9888, answered by each server. The log chooser lists the servers found above "Open a log"; Connect to server… takes an address. Optional shared password (HMAC challenge, never sent; see the Security section of NETWORK.md for what it does not protect). |
| Several DX clusters at once on the server, spot fan-out | `internal/server` | done | One telnet connection per enabled node, each reconnecting on its own. Spots are passed on once (same call within 2 min and 500 Hz is a repeat). The server keeps the spots of the last 30 minutes (`spots.json`, kept over a restart) and sends them to a station when it connects, so its band map starts full. A station's own spots go to the clusters and the other stations; its Cluster window shows the server's feed and sends commands to it. |
| Number server (serial numbers) | `internal/server`, `internal/app` | done | One counter per serial key of the contest. Each station keeps one number reserved per key, so logging never waits; a reserved number left unused is skipped. Offline, numbers come from the local copy. |
| Network status and talk | `internal/server`, desktop Network window (Alt+J), Network chat (Alt+I) | done | Stations with operator, band, mode, frequency, run/S&P and QSO count (a station that changes its ID is listed once, under the new one); the chat is kept on the server (the last 200 lines go to a station when it joins). |
| Joining a server from the browser UI | `internal/ui/web` | partial | Desktop only for now: the browser UI has no server list or connect dialog. A station's copy of a server log (`network/*.opl`) opened in it does reconnect to its server, and its network panel and chat work. |
| TX interlock, partner window, pass frequency | — | not done | Stations report TX state (`info.tx`); nothing acts on it yet. GAB is the network chat. |
| N1MM-compatible UDP broadcasts (RadioInfo, contactinfo, spot, rotor) | `internal/network` | done | |
| Live score reporting (LiveScoreSchema.xsd) | `internal/livescore` | done | |
| QRZ.com and HamQTH lookups | `internal/lookup` | done | The password is kept in the system credential store (`internal/secret`: macOS Keychain, Windows Credential Manager, Linux Secret Service), never in settings.json; a cleartext one from an older file is moved there on load. If the store refuses it, the other settings are still saved and the operator is told the password lasts only until OpenLog closes. Answers, "not found" included, are saved in `lookup-cache.db` next to `settings.json` (SQLite, shared by all logs and runs; `lookup.Store`, opened by `app.Manager`). A saved answer is shown at once (Station info window: "saved YYYY-MM-DD, checking…"; browser Alt+L the same), then the service is still asked, once per call per run, and its answer replaces it. When the service cannot be reached, the saved answer is used. The world map uses saved grids without asking. A portable call the service does not know (K1ABC/P, DL/K1ABC/P, K1ABC/QRP) is asked again as the home call (`cty.BaseCall`) and the answer kept under the call as typed; a slashed call with its own record (VP8/K1ABC) is answered as is. Saved answers fall back to the home call the same way. |
| Call rating border on the entry line | `internal/app` (`Station.RateCall`), desktop entry line, browser `#entryForm` | done | 0.5 s after the call stops changing, the call (or its base call) is checked against the check partials list and QRZ.com / HamQTH (a saved lookup answer rates it at once, the service's answer then replaces it): both know it green, one yellow, neither red. Without a lookup service, or when it cannot be reached, the list alone decides (green / red). Thin border at 60 % opacity. |
| ON4KST chat | — | not done | |
| Contest calendar on the log chooser | `internal/calendar`, `internal/app` (`Manager.UpcomingContests`), desktop and browser choosers | done | The WA7BNM Contest Calendar's RSS feed (contestcalendar.com, the coming week): contests longer than 2 hours that have not ended, by start time (UTC), with their length; one on now is highlighted ("On now until …"). A contest OpenLog has a definition for (matched by title: `Library.MatchTitle`) opens the new-log dialog for it; the others, and the info button / details link, open the calendar's page for the contest. The feed is read when the chooser shows, at most every 6 hours, and kept in `calendar.rss` beside the settings, so it shows offline. Setting `contest_calendar` (default on) turns it off. Not done: contests further ahead than the feed's week, local times. |
| Update check | `internal/update`, `internal/app` (`Manager.CheckUpdate`) | done | Asks GitHub's API for the latest published release (pre-releases and drafts skipped) and compares semantic versions with `version.Number`. Desktop: at start when the `check_updates` setting is on (default), in the background, a newer release shows as a notice with Download… on the log chooser or in the entry line's status; Help → Check for updates asks again and shows the release notes. Browser UI: the same notice and a Check for updates button on the log chooser. CLI: `openlog version -check`. It only opens the release page: downloading and installing is left to the operator. |
| Installers | `scripts/`, `.github/workflows/release.yml` | done | Windows NSIS installer (.exe, Program Files, Start menu, Installed apps entry, uninstaller), macOS Apple silicon disk image (.dmg, drag to Applications; ad-hoc signed, not notarized), Debian/Ubuntu package (.deb, amd64). Each carries the logger, the command line and both server programs (macOS: OpenLog.app and OpenLog Server.app; Linux and Windows: an OpenLog Server menu entry). Built and published as a GitHub release when a `v*` tag is pushed. |

## Windows (UI panels)

The desktop application (`internal/ui/desktop`, Fyne) and the browser UI
(`internal/ui/web`) both have: log chooser (recent / open / new log: pick a contest, then a dialog asks for the station data, the callsign of the last log filled in), entry
line with ESM and the usual contest keys, log with QSO edit/delete, check partial / N+1 /
in-log, summary, rate, multipliers (worked lists and custom lists), band map,
DX cluster, network status and talk (joining a server: desktop only), export/import, contest configuration,
function key message editor (CQ and S&P messages side by side), settings, run/S&P, operator (OP).

The desktop window has a menu bar and toolbar, the log block docked at the bottom left (the last few QSOs —
Settings → Log columns… → Log lines, default 6 — above the entry
line, older ones scroll; typing with nothing focused goes to the call
field), and movable
inner windows above it: Check
partials, Check N+1, Check callsign, Check multipliers, Station info,
Summary, Rate, Multipliers, Statistics, Band map, World map, Cluster,
Solar data, Network. The View menu and toolbar open
and close them; View → Save / Restore window layout and View → Reset
window positions; layouts are saved per log in `formlayout` under form
ids 9001+ (other rows are kept). "Floating" OS windows are not done.

The log and entry line are grouped as Band, Time
(HH:MM), Callsign | Snt, Nr, Rcv, received exchange | Pts, Mult (for
contests with multipliers), without grid lines. QSO number, frequency,
mode, period and heading are optional (Settings → Log columns…);
otherwise frequency, mode and the current period (P1, P2… with its time
window) are in the status strip. Function key messages are sent from the
keyboard and Keyer → Send. Check windows use fixed
colours: not worked white, needed on this band/mode lime, dupe dark red,
on steel blue.

Call-field commands (`NEW`, `OP`, `ESM`, `SELFSPOT`, mode words, a
frequency + Enter …) and the `{name}` message placeholders are listed in
[COMMANDS.md](COMMANDS.md). A word of three or more letters without a digit
that is not a command is reported instead of becoming a callsign; a
frequency outside the amateur bands is reported.
Check callsign: where the call in the entry line is in
the log, by mode group and band, or by period for contests whose dupe rule
is per period (ES-LL-KV: P1–P4); cells show the QSO time
and the entry's own cell is highlighted. Check multipliers: the call's multipliers with the time each was worked
in its counting scope (band, period, mode), and the DXCC line with short /
long path and sunrise / sunset. Clicking a worked cell edits that QSO.
A "Station info" window shows QRZ.com / HamQTH data for the call
being typed (looked up once typing pauses; cached). The DX cluster window searches the built-in node list like the
contest search. The browser UI still has the earlier fixed layout and none
of these commands.

Statistics (desktop, View → Statistics → Activity by hour / Operators /
Beam headings; charts drawn with fyneline): an activity chart (All QSOs,
Valid QSOs, Dupes, Multipliers, Points, Score, Points per QSO,
Distance (km), km per QSO; all bands, by band or one band; mode filter;
per hour or running total), continents donut with "EU [33.3%]" labels, QSOs per
operator per band with an operator table, and an azimuth rose (QSOs
per 10° of beam heading). Not done: target tracking, hourly
comparison and station-type (Run/S&P) statistics.

Rate (View → Rate, toolbar; desktop and browser), OpenLog's own
definitions: Past 60 min and Past 10 min (QSOs in that window, as per hour),
Over 10 / 100 QSOs (the 9 / 99 intervals between the last 10 / 100 QSOs over
the time they span; "--" until known), Hour HHz (QSOs since the start of the
current UTC hour); Running / Search & pounce from run streaks (QSOs by one
station on one band, each within 1 kHz of the streak's first QSO and at
most 15 minutes after the previous one; streaks of 3 or more are runs; not
the RUN/S&P button); Next QSO / Next new mult / Mult equals, the score a
QSO with average points adds without and with a new multiplier for a
points × multipliers score, shown when the contest has multipliers. Not
done: a rate context menu (units, band/mode filters, targets,
projected score and its other optional lines) and WRTC layout.

World map (View → World map, toolbar): the
earth drawn from Natural Earth outlines (land, lakes, country borders),
darker in the gray line between the sunset and
twilight terminators and darkest on the night side, centred on the home
station and redrawn every minute. The sun's position follows NOAA's Solar
Calculator (Meeus) and each pixel is shaded by the sun's elevation there;
"Ionospheric gray line (D to F layer)" runs the gray line from sunset on the D layer (75 km) to
sunset on the F layer (300 km). Dots mark the home station (white) and
the station in the entry line (magenta); country prefixes ("Country prefixes" in the context menu, on by default) are
written at each country's centre from the country file, the larger
countries first, leaving out those that would overlap, so zooming in
shows more of them; a bar under the map gives that
call's azimuth, country and distance in km, or the home station while no
call is typed. Stations are placed by a grid typed in the exchange, else
their grid on QRZ.com / HamQTH (when configured), else their country;
home by the station grid, QRZ.com / HamQTH, else country. Context menu:
Day and night (Shade the night side, Day/night line only — a yellow line
and the sun —, Twilight Civil (sun 6° down) / Nautical (sun 12° down),
Ionospheric gray line (D to F layer)),
Display spotters (None, On station's band(s), On all bands: dots where
cluster/skimmer spotters of our call are, radio 1 red, radio 2 yellow),
Projection (Mercator, Azimuthal equidistant around the station), Zoom
in/out and the mouse wheel; "Zoom to worked station" (on by
default): once the entry's station is located the map shows it and home
as large as both fit, the short way round (Mercator: a window around both
with a quarter of their extent as margin but at most 6° (about 670 km),
so distant stations still fill the map, longitudes scaled by the cosine
of the middle latitude, at least 3° high; azimuthal: the circle's edge at
4/3 of the distance, at most 670 km beyond the station; the whole earth
when they need more). Zoomed and
fitted maps are drawn at full detail for the part shown (graticule 30° down
to 1°), not magnified. A change of view moves smoothly in about 250 ms
(the scale changes at an even pace about the point both views show at
the same place, so what both show stays in sight; the two pictures blend;
`worldmap.Between`), in the browser by CSS transforms from the
picture's `X-Map-Frame` header. Moves show the map without country
prefixes and with the markers at their own size (the browser fetches a
`plain=1` copy for this); the prefixes appear when the move ends, so
text is never magnified. Options are saved in settings (`world_map`).
The browser UI has the same map as a panel. Not done: "Copy as
image" (Fyne's clipboard is text only).

Solar data (View → Solar data):
solar-terrestrial readings from N0NBH's XML feed at hamqsl.com
(`internal/solar`) — solar flux, sunspots, A and K index, X-ray, 304 Å,
proton and electron flux, aurora and its latitude, solar wind, Bz,
geomagnetic field, signal noise, MUF / foF2 when reported — the
calculated HF conditions for four band groups by day and night, and the
VHF conditions (aurora, sporadic E on 2 m, 4 m and 6 m). Values are
coloured good / fair / poor: K index 0–3 / 4 / 5+, A index ≤15 / 16–29 /
30+ (NOAA), X-ray A–B / C / M–X (NOAA R scale), geomagnetic field quiet /
unsettled–active / storm, conditions as the feed rates them. The window
asks when it opens and every ten minutes while open; the feed goes to the
service at most hourly (10 minutes after a failure) and keeps the last
answer in `solar.xml` beside settings.json, shown at the next start and
while offline with a note. The browser UI has the same panel
(`GET /api/app/solar`), refreshed every ten minutes.

Not done as panels (data is available through the API): gridsquare map, clock,
QSY wizard, activity timeline, skeds, band notes, QTC windows, contest
simulator (MorseRunner / SuperSimulator), script manager (C# scripting
through Roslyn), customizable keyboard/MIDI maps, colour/font editors.
