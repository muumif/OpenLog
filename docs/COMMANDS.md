# Call-field commands and message placeholders

## Commands

Type a command in the call field and press Enter. Commands are not case
sensitive. **Help → Keyboard and commands** (or `HELP`) shows this list in
the program, with a search box. The table is `app.Commands`; `TestCommandsDocumented` checks
that every command is listed here.

| Command | What it does |
|---|---|
| `NEW` | create a new log |
| `OPEN` | open a log |
| `CLOSE` | close the log (asks first) |
| `REOPEN` | close and open the log again |
| `RELOAD` | read the contest definitions and reference data again |
| `EXPORT` | export the log as Cabrillo |
| `IMPORT` | import QSOs (ADIF or Cabrillo) |
| `BACKUP` | save a copy of the log in the backup folder |
| `DELETEALL` | delete every QSO (asks first) |
| `RESCORE` | score the whole log again |
| `QUIT`, `EXIT` | quit OpenLog (asks first) |
| `OP` | change the operator |
| `OPOUT` | log the operator out |
| `RUN` | running: calling CQ |
| `SP` | search and pounce (Ctrl+Tab switches between run and S&P) |
| `ESM` | turn Enter sends messages on or off |
| `REPEAT` | turn the repeating CQ on or off |
| `SELFSPOT` | spot myself on the cluster |
| `ONLINE` | connect to the network server again (or choose one) |
| `OFFLINE` | disconnect from the network server; QSOs are kept and sent later |
| `SYNCALL` | compare the whole log with the network server's |
| `SETTINGS` | open the settings |
| `NETWORK` | connect to a network server |
| `KEYER` | open the keyer settings |
| `MESSAGES` | edit the function key messages |
| `RECONNECT` | reconnect radios, keyer and other hardware |
| `VERSION` | show the version |
| `HELP` | show keys and commands |

### Mode and frequency

| Typed | What it does |
|---|---|
| a mode word | switch the entry line and its radio to that mode |
| a frequency in kHz, e.g. `14025` | set the entry frequency and tune the entry line's radio there; outside the amateur bands it is reported and nothing changes |

Mode words: `CW`, `SSB`, `USB`, `LSB`, `AM`, `FM`, `RTTY`, `PSK31`,
`PSK63`, `PSK125`, `FT8`, `FT4`, `Q65`, `JS8`, `JT65`, `MSK144`. `USB`
and `LSB` log as SSB but set the radio to that sideband.

### Words that are not commands

Callsigns always contain a digit, so a word of three or more letters
without one that is not in the tables above (`SWAP`, a typo) is never
taken as a callsign: the status line says it is not a command and the
call field is cleared. When a command is close it asks "Did you mean …?":
for a typo (`REPAT` → `REPEAT`, `SETINGS` → `SETTINGS`, `RTYY` → `RTTY`),
the start of a command (`MESS` → `MESSAGES`), or a word another logger
uses (`OPON` → `OP`, `OPOFF` → `OPOUT`, `SNP` → `SP`, `AUTOCQ` →
`REPEAT`, `SETUP` → `SETTINGS`, `MACROS` → `MESSAGES`; the list is
`app.OtherLoggerWords`). Shorter words (`DL`, `K`) and anything with a
digit or `/` are callsigns.

## Message placeholders

Function key messages (the contest's `messages:` and the ones edited with
`MESSAGES`) are plain text with names in braces. Names are not case
sensitive; an unknown name or a lone `{` is sent as typed. The list is
`macro.Placeholders`.

| Placeholder | Becomes |
|---|---|
| `{mycall}` | my callsign |
| `{call}` | the worked station's callsign as entered |
| `{corrected}` | the callsign as entered now (to send a corrected call) |
| `{rst}` | report sent (599 / 59 when empty) |
| `{rst_cut}` | report sent in cut numbers, 9 as N and 0 as T (5NN) |
| `{rst_rcvd}` | report received |
| `{serial}` | serial number sent, three digits (001) |
| `{serial_nopad}` | serial number sent, no leading zeros |
| `{serial2}` | serial number sent, two digits (01) |
| `{exchange_or_serial}` | my exchange, or the serial number when I have none |
| `{exchange_or_itu_zone}` | my exchange, or my ITU zone when I have none |
| `{exchange}` | my exchange (contest configuration) |
| `{state}` | my state or province |
| `{grid}` | my locator |
| `{grid4}` | my locator, four characters |
| `{cq_zone}` | my CQ zone |
| `{itu_zone}` | my ITU zone |
| `{country}` | my country prefix |
| `{name}` | my name |
| `{power}` | my power category |
| `{class}` | my class |
| `{operator}` | the operator's callsign |
| `{freq}` | frequency in kHz |
| `{band}` | band |
| `{mode}` | mode |
| `{time}` | QSO time, HHMM UTC |
| `{radio}` | the entry line's radio, 1 or 2 (in SO2V 1 for VFO A, 2 for VFO B) |
| `{otherfreq}` | the other entry line's frequency in kHz, to send a station there (empty with one line) |
| `{log}` | log the QSO (as Enter) |
| `{f1}` … `{f12}` | send that function key message |
| `{zone}`, `{dok}` … | the received exchange field with that id in the contest's `exchange:` |

Example: `{call} {rst} {serial}` on Ins sends the call and the exchange;
`TU {mycall}{log}` on + thanks and logs.
