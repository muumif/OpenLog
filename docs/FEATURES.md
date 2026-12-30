# OpenLog features

## Contests

- **39 contests built in** ([contests/](../contests/)), written from the
  sponsors' rules: CQ WW, CQ WPX, ARRL DX, IARU HF, EU HF, SAC,
  NRAU-Baltic CW and SSB, CQ WW/WPX RTTY, CQ 160, CWT, WAG, OK-OM, SP DX,
  YOTA, IOTA, WW Digi, Stew Perry, WAE (CW/SSB and RTTY, QSOs only),
  ES-LL-KV, ES Käsivõtmevõistlus, 9A DX, ARRL 10 m, ARRL 160 m,
  ARRL RTTY Roundup, ARRL Field Day, All Asian DX, JIDX, UBA DX, PACC,
  HA DX, ARI DX, King of Spain, Helvetia, YO DX, ES Open, Baltic Contest.
- **Your own contests** as simple YAML files ([CONTEST-FORMAT.md](CONTEST-FORMAT.md)).
- **General log** for everyday logging, with name and comment fields.
- **Scoring** as you log: points, multipliers and a summary by band,
  mode or period.
- **Dupe checking**, serial numbers and periods as the rules say.
- **Contest clock:** time to the start or end, and operating time where
  the rules limit it.
- **Band change rules** (such as YOTA's) counted down and warned about.

## Logging

- **Check windows:** check partials, N+1, check callsign, check
  multipliers and station info from QRZ.com or HamQTH.
- **Call rating:** the entry line's border shows whether a call is known.
- **Prefill** of the exchange from earlier QSOs with the station.
- **Contest keyboard:** ESM, run and S&P messages, F-keys, Ins and +.
- **Shortcut keys** changed in Settings → Keyboard, for a key the desktop
  takes (Alt+F10 on GNOME) or a habit from another logger.
- **Commands** typed in the call field ([COMMANDS.md](COMMANDS.md)),
  with "Did you mean …?" for a typo.
- **Edit, delete and undo** QSOs; X-QSOs; lock the log.
- **Notes on QSOs** with Alt+N.
- **Opens `.dxn` and `.dxl` logs** as a copy; saves `.opl` logs with
  automatic backups.

## Import and export

- Cabrillo 3.0 export and import.
- ADIF 3.1.5 export and import.
- Text, CSV and summary export.
- EDI (REG1TEST) export.

## Station hardware

What has been tested on real equipment: [RADIOS.md](RADIOS.md).

- **Radios (CAT)** over serial, TCP, UDP or TCI: Icom, Yaesu, Kenwood,
  Elecraft, Flex, Expert, ELAD, QRP Labs, TenTec, Xiegu and more; 119
  models.
- **CW** with a WinKeyer, serial keying or the radio's CAT, with the
  CW being sent shown under the entry line.
- **Voice keyer** with a WAV file per key.
- **Contest recorder** to MP3; every QSO plays back from the log.
- **SO2R** with an OTRSP controller: an entry line per radio, one above
  the other or side by side; a message on one radio stops the other's,
  and each radio's band goes to the band outputs.
- **SO2V**: an entry line for each of a radio's two VFOs; you hear the
  VFO of the line you type on, and the message's VFO transmits.
- **Dual CQ** on the two radios, and the CQ repeat on one radio waiting
  while you work the other; a band map for each.
- **Rotator**: PstRotator and GS-232.
- **Antenna switching** through an antenna server.

## Spots, network and services

- **DX cluster** with a built-in node list, skimmer spots and
  self-spotting.
- **Band map** by mode, with dupes and multipliers coloured.
- **Told when you are spotted.**
- **Multi-op network** ([NETWORK.md](NETWORK.md)): a server keeps the
  master log, serial numbers, cluster spots and chat. Stations log on
  when it is away and catch up later, and paired stations share a radio.
  An SO2R or SO2V station shows both radios, and each of its entry lines
  gets its own serial numbers.
- **N1MM-compatible UDP broadcasts.**
- **Live score** reporting to score servers.
- **QRZ.com and HamQTH lookups**, also offline.
- **Update check** for new releases.

## Windows

Movable windows over the log, with the layout saved per log:

- Summary, Rate and Multipliers.
- Statistics by hour, band, mode, continent and operator.
- World map with the gray line.
- Solar data and HF conditions.
- Contest calendar for the coming week.
- Network status and chat.
- Right-click menus everywhere, and settings grouped in eight pages.

## Not yet

- Contests: QTCs (WAE), check windows, call-history files, points
  tables, categories in contest files.
- Hardware: OmniRig, LPT ports, microHAM / EZMaster / MOAS SO2R, EA4TX
  rotators, spectrum and waterfall displays, RTTY decoders, MIDI and
  extra keyboards, TCI audio, named pipes.
- Services: ON4KST chat, Super Check Partial upload, TX interlock,
  passing a frequency between stations.
- Windows: band plan editor, floating windows, skeds, band notes, QSY and
  grid square maps, rate options and targets, copying the world map,
  colour editors, scripting.
- EDI import; LGS, OBF and XDT formats.
