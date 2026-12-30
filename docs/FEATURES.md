# OpenLog features

## Logging

- **39 contests built in** ([contests/](../contests/)), written from the
  sponsors' rules: CQ WW, CQ WPX, ARRL DX, IARU HF, EU HF, SAC,
  NRAU-Baltic CW and SSB, CQ WW/WPX RTTY, CQ 160, CWT, WAG, OK-OM, SP DX,
  YOTA, IOTA, WW Digi, Stew Perry, WAE (CW/SSB and RTTY, QSOs only),
  ES-LL-KV, ES Käsivõtmevõistlus, 9A DX, ARRL 10 m, ARRL 160 m,
  ARRL RTTY Roundup, ARRL Field Day, All Asian DX, JIDX, UBA DX, PACC,
  HA DX, ARI DX, King of Spain, Helvetia, YO DX, ES Open, Baltic Contest.
- **Your own contests** as YAML files ([CONTEST-FORMAT.md](CONTEST-FORMAT.md)):
  bands, modes, exchange fields and checks, dupe rules, points,
  multipliers, periods, score formula, function key messages, Cabrillo
  and ADIF output.
- **General log** for everyday logging: any band and mode, no dupes
  ("worked before 2×, last …" instead), name and comment fields.
- **Dupe checking** per contest rules; the entry line turns red on a dupe.
- **Scoring** live: points, multipliers, summary by band, mode or period.
- **Check windows**: check partials (Super Check Partial database and the
  log), N+1, check callsign (where the call is already in the log),
  check multipliers, station info from QRZ.com / HamQTH with the
  operator's photo; clicking the source opens the call's page.
- **Call rating**: a coloured border on the entry line shows whether the
  check partials list and QRZ.com / HamQTH know the call.
- **Prefill** of the exchange from earlier QSOs with the station; a
  prefilled value goes again when the call is corrected to another one.
- **ESM** (Enter Sends Message), run and S&P message sets, function key
  message editor, full contest keyboard (F1–F7, Ins, +, Space, Ctrl+W,
  Ctrl+Tab for run / S&P …) and call-field commands
  ([COMMANDS.md](COMMANDS.md)); the keyboard help has a search box.
  A mistyped command, or another logger's (`OPON`), gets "Did you mean …?".
- A dialog opens with the cursor in its text field, after the text already
  there, so you type straight away. **Esc** closes the open dialog or menu,
  like its Cancel button; **Enter** in a dialog's text field saves or
  sends, like its Save, Send or OK button.
- **Edit and delete QSOs** in the entry line or an edit window; undo a
  wiped entry; X-QSOs; rescore; lock the log read-only.
- **Notes on QSOs:** Alt+N adds a note to the QSO selected in the log (or
  the last one), kept with its time and station ID in a CSV file beside
  the log (`<log>.notes.csv`).
- **Periods and serial numbers** per contest rules (per band, per mode).
- **Contest clock** in the status bar: time to the start or the end, and
  the operating time used where the rules limit it (CQ WPX, WAE, ARRL
  10 m, CQ 160, Stew Perry).
- **Band change rules** (YOTA's 10-minute rule for run stations, changes
  per hour): a countdown in the status bar, and a warning when a QSO
  breaks the rule.
- **Logs** are `.opl` files (SQLite); `.dxn` and `.dxl` logs open as a copy.
  Automatic backups.

## Import and export

- Cabrillo 3.0 export and import.
- ADIF 3.1.5 export and import (including N1MM fields; name and comment
  are read back into the general log).
- Tab-delimited text, CSV, summary text.
- EDI / REG1TEST export (one band per file).

## Station hardware

What has been tested on real equipment: [RADIOS.md](RADIOS.md).

- **Radios (CAT)** over serial, TCP or UDP: Kenwood, Elecraft, Flex,
  Expert, ELAD, QRP Labs, TenTec, Xiegu, Yaesu (modern and legacy), Icom
  CI-V, and TCI (Expert, Thetis, AetherSDR); 119 models, found with a
  search in the radio settings.
- **CW**: WinKeyer v2/v3, serial DTR/RTS keying with PTT, or CW through the
  radio's CAT (Icom follows OpenLog's speed and Esc stops it). Speed
  changes from the keyboard or `++`/`--` in messages; `{rst_cut}` sends
  the report in cut numbers (5NN).
- **Live CW line** under the entry line: the message being sent, each
  character coloured as it is keyed; a message queued meanwhile is added
  to the line (F4 twice shows the call twice), and a line longer than
  the entry line drops its start (WinKeyer, including microHAM's
  WinKey port, and serial DTR/RTS keying; not CAT). On by default, off
  in the keyer settings.
- **Voice keyer** (WAV files per key), keying PTT through CAT. It can
  switch the radio to data mode (USB-D) while a message plays, for radios
  such as the IC-7600 that send the computer's audio only there.
- **Contest recorder** (Recorder window): records the radio's audio and
  the microphone (each its own channel) to MP3 at a chosen bitrate, with
  the disk space an hour takes shown; Start, Stop and the time recorded;
  every QSO logged while recording plays back from its log row's
  right-click menu. Needs ffmpeg.
- **SO2R** with an OTRSP controller.
- **Rotator**: PSTRotator (UDP) and GS-232; point at the worked station,
  short or long path.
- **Antenna switching** through an antenna server.

## Spots, network and services

- **DX cluster** over telnet with a built-in node list (RBN, VE7CC,
  W3LPL …); skimmer SNR and WPM; self-spotting where the contest allows.
- **Told when you are spotted:** a spot of your call by someone shows on
  the status line; a skimmer's once per band every 10 minutes.
- **Band map** in sections by mode (CW, SSB, RTTY, digital), with dupe and
  multiplier colours and your own call in blue, aging, sorting and a mode
  filter; Ctrl+Up / Ctrl+Down tunes to the next spot still to work.
  Taking a spot of another station starts a new QSO (Ctrl+Z brings the
  entry line back).
- **Multi-op network** ([NETWORK.md](NETWORK.md)): a server program (with
  a window, or headless with a web admin page) keeps the master log, the
  serial numbers, the cluster connections (each station's Cluster window
  shows them and their state) and the chat. Stations find it on the
  LAN, keep their own copy, log offline and catch up when back; edit
  conflicts are shown and can be re-applied. Stations can be paired as
  partners: each sees the call the other is typing (`P:` above the entry
  line), and one without a radio follows the other's frequency and mode.
- **N1MM-compatible UDP broadcasts** (radio info, contacts, spots, rotor).
- **Live score** reporting to score servers.
- **QRZ.com and HamQTH lookups**, cached on disk and used offline.
- **Update check** against the latest GitHub release, at start and on
  request, in the logger and in the network server.

## Windows

The desktop app has movable inner windows over a docked log and entry
line; layouts are saved per log.

- Summary, Rate (last 10/60 min, over 10/100 QSOs, run vs S&P, value of
  the next QSO and next multiplier), Multipliers.
- Statistics: activity by hour (QSOs, mults, points, score, distance; per
  band and mode), continents, QSOs per operator, beam headings.
- World map with the gray line, twilight and the night side, Mercator or
  azimuthal projection, zoom to the worked station, cluster spotters of
  your call, country prefixes.
- Solar data from N0NBH: indices, HF and VHF conditions, coloured good /
  fair / poor.
- Contest calendar on the log chooser (WA7BNM, the coming week); a
  contest OpenLog knows opens a new log for it.
- Network status and chat.
- Right-click menus in the log and the windows, in one order: what was
  clicked (a QSO, a call, a spot), the window's options, its actions and
  its settings. A QSO can be edited, played back, excluded from the score
  or looked up; a call or spot put in the entry line, tuned or looked up.
- Settings in eight pages (General, Operating, Radios, CW and voice,
  Recorder, Station accessories, Cluster, Network and services), each
  reachable from the Settings menu; settings that don't apply to the
  current choice are hidden, and the contest and station dialog groups
  the log's station, location, category and Cabrillo contact fields.

## Not yet

- Contests: QTCs (WAE), check windows, call-history files, points
  tables, categories in contest files.
- Hardware: OmniRig, LPT ports, microHAM / EZMaster / MOAS SO2R, EA4TX
  rotators, spectrum and waterfall displays, RTTY decoders, MIDI and
  extra keyboards, TCI audio, named pipes.
- Services: ON4KST chat, Super Check Partial upload, TX interlock and pass
  frequency between stations.
- UI: band plan editor, floating OS windows, the skeds, band notes, QSY
  and gridsquare map windows, rate options and targets, copying the world
  map as an image, keyboard and colour editors, scripting.
- EDI import; LGS, OBF and XDT formats.
