# OpenLog contest definition format

OpenLog's own contest definitions are YAML files in `contests/`, one per
contest, built into the program. This page is the reference for writing
them. The format version is **1**. [CONTEST-FILES.md](CONTEST-FILES.md)
covers where contest files are found, the built-in definitions and the
engine keys a file is lowered into.

## Ground rules for contributors

- **Write from the sponsor's rules.** Read the current published rules (link
  them in `rules:`) and put the date you checked them in `checked:`. Do not
  copy or transcribe another logger's definition file. Contest rules are
  facts you may use; another program's file is someone else's work.
- **Licence.** Definitions are CC BY 4.0 (`contests/LICENSE`); start every
  file with `# SPDX-License-Identifier: CC-BY-4.0`.
- **Check your work.** `openlog validate` must report 0 errors.
  `go test ./internal/contest/` compiles every shipped file. Add a few
  hand-worked QSOs to `TestDefinitionRules` (`internal/app/rules_test.go`)
  and check the points and multipliers against the rules.
- **File name.** `<id>.yaml`, where `id` is lower case (`cqww`, `arrldx`).

Unknown keys are errors, reported with their line number, so a typo never
goes unnoticed.

## Example

```yaml
# SPDX-License-Identifier: CC-BY-4.0
format: 1
id: cqww
name: CQ World Wide
group: DX
web: https://www.cqww.com/
rules: https://www.cqww.com/rules/
checked: 2026-10-30

bands: [160, 80, 40, 20, 15, 10]
modes: [CW, SSB]
dupes: band
min_off_time: 60m
schedule: {start: sat 00:00, length: 48h}

sent: [rst]
exchange:
  - {id: zone, label: Zone, kind: cq_zone, required: true, copy: true, max_length: 2,
     check: '0?[1-9]|[1-3][0-9]|40'}

points:
  - {when: {dest: {country: same}}, points: 0}
  - {when: {my: {continent: NA}, dest: {continent: NA}}, points: 2}
  - {when: {dest: {continent: same}}, points: 1}
  - {points: 3}

multipliers:
  - {name: Countries, kind: country, per: band, skip: {dest: {call: {match: '/MM$'}}}}
  - {name: Zones, kind: cq_zone, field: zone, per: band}

cabrillo:
  contest: 'CQ-WW-{mode}'
  qso: [freq, mode, date, time, mycall, rst, cq_zone, call, rst_rcvd, zone, transmitter]
```

## Top-level keys

| Key | Meaning |
|---|---|
| `format` | Always `1`. |
| `id` | Lower case id, the same as the file name. |
| `name` | The contest's name, stored in log headers. |
| `aliases` | Other names of the contest (e.g. in older log headers); a log whose header names one of them opens with this definition. |
| `group`, `web`, `rules`, `checked` | Group in the contest list, home page, rules URL, date the rules were last checked. |
| `general` | `true`: a general log (everyday logging, not a contest). It is listed before the contests, the new-log form leaves out the contest category (sent exchange, category, power, assisted, band), `dupes` defaults to `none`, the entry line says when and how often the call was worked before, the Check callsign window shows only the bands in use, and ADIF leaves out the contest fields (`SRX_STRING`, `STX`, `CONTEST_ID`). `general.yaml` is the built-in one. |
| `country_list` | Country list for `country` fields and multipliers: `wae` (default: DXCC entities plus the WAE list's extra European countries, as CQ and DARC contests use) or `dxcc` (DXCC entities only). |
| `bands` | Band names (`160` … `10`, `6`, `2`, `70CM` …). |
| `modes` | `CW`, `SSB`, `RTTY`, `FT8` … |
| `mode_groups` | Radio modes that count as one of the `modes`, e.g. `{DIG: [RTTY, FT8, FT4, PSK31]}`: such QSOs are duped and scored as `DIG`. Without it a radio mode maps to the contest mode of the same family (CW, phone, RTTY, other digital). |
| `dupes` | Once per `contest`, `band` (default), `mode`, `band_mode`, `period`, `period_band`, `period_mode`, `period_band_mode`; `none`: a repeat is never a dupe. |
| `dupe_window` | Re-working is allowed after this time, e.g. `30m`. |
| `portable_distinct` | `true`: K1ABC and K1ABC/P are different stations. |
| `min_off_time` | Shortest off time, e.g. `60m`: shorter breaks count as operating time (statistics, contest clock). |
| `first_serial` | First serial number sent (default 1). |
| `schedule` | When the contest runs, for the contest clock in the status bar: `{start, length, operating}`. `start` is the UTC start, `sat 00:00` for a weekday or `"10:00"` for a contest held on set dates (the round the first QSO falls in); a list for several sessions a week (`[wed 13:00, thu 03:00]`). `length` is the contest length (`48h`). `operating` is the most operating time per operator category, e.g. `{single-op: 36h}`, or `{all: 36h}` for everyone; breaks of `min_off_time` or more are off time. Contests with `periods` have a clock without it; for a local-time start the clock starts with the first QSO. |
| `band_changes` | A band change rule, shown as a countdown in the status bar and warned about when a QSO breaks it: `{min_time, per_hour, running_only, categories}`. `min_time` (e.g. `10m`) is how long the station stays on a band, counted from its first QSO there; `per_hour` the band changes allowed per clock hour. `running_only: true` applies it only while running (CQ); `categories` limits it to those operator categories (e.g. `[MULTI-OP]`). Only the station's own QSOs count, X-QSOs don't. |
| `periods` | `{count, length, first_hour, contest}`: `count` periods of `length` (or as many as fit in `contest`), following the clock. `first_hour` is the UTC start hour; omit it for contests that start at a local time (the contest then starts at the period boundary before the first QSO, e.g. 07:30 for a 09:30 local start with 15-minute periods). |
| `sent` | Which sent items are log columns: `rst`, `serial`. |
| `exchange` | Up to 4 received fields (below). |
| `points`, `band_factor` | QSO points (below); `band_factor: {160: 2}` multiplies the points per band. |
| `multipliers` | Up to 3 multipliers (below). |
| `list` | The contest's multiplier list (below). |
| `score` | `points * mults` (default), `points` (no multipliers), or an expression. |
| `score_by` | Summary rows: `band` (default), `mode`, `band_mode`, `period`, … |
| `messages` | Function key messages (below). |
| `cabrillo`, `adif`, `livescore` | Export settings (below). |

## Exchange fields

```yaml
exchange:
  - id: zone            # name used everywhere else in the file (dest.zone, {zone}, field: zone)
    label: Zone         # column caption (default: id)
    kind: cq_zone       # serial, cq_zone, itu_zone, grid, grid4, list, name, text, note, continent
    required: true
    numeric: true
    copy: true          # prefill from an earlier QSO with the station
    hidden: false
    slash: false        # allow "/" in the field (not acted on yet)
    max_length: 2
    min_length: 1
    check: '[0-9]+'     # one or a list of regexes; the whole value must match one
    in_list: true       # or be in the multiplier list
    format: 'pad2(field_value)'   # expression that rewrites the value
```

`note` is free text, such as a comment: it keeps lower case and spaces as typed,
and in the entry line Space, `+`, `=` and `;` are typed instead of acting as
keys (Tab or Enter leave the field). The other kinds are upper case.

An ADIF field whose value is one exchange field (`adif: {NAME: '{dx_name}'}`)
is also read back into that field when an ADIF file is imported, so logs
from other programs keep the name and comment.

`kind_by` instead of `kind` picks the kind by condition (the first that holds):

```yaml
    kind_by:
      - {when: {my: {country: [K, VE]}}, kind: text}
      - {kind: list}
```

Exchange ids must not be built-in names (`call`, `rst`, `serial`, `name`,
`state`, `exchange` …); loading tells you if one is.

## Conditions

`when` (points), `skip` and `rules` (multipliers), `valid_for` (list) and
`kind_by` take a condition. A condition tests fields of your own station
(`my`) and the worked station (`dest`), plus `band` and `mode`. All tests
must hold. `any` holds when one of its conditions does, `not` negates, and
`expr` is an expression (below).

```yaml
when:
  my:   {continent: NA}
  dest: {country: [K, VE], call: {match: '/MM$'}, continent: {not: EU}}
  band: [160, 80, 40]
  any:  [{dest: {zone: '05'}}, {dest: {zone: '06'}}]
```

A field test is a value (`NA`), a list of values (`[K, VE]`),
`{match: regex}` (searched anywhere in the value, Go regex syntax), `same` or
`different` (compared with the other station's field), or `{not: <test>}`.
Values are compared upper case.

**Own-station fields** (`my.`): `call`, `country`, `continent`, `cq_zone`,
`itu_zone`, `prefix`, `call_area`, `exchange`, `state`, `grid`, `class`,
`category`, `overlay`, `power`, `mode`, `station`, `name`.

**Worked-station fields** (`dest.`): `call`, `country`, `continent`,
`cq_zone`, `itu_zone`, `prefix`, `call_area` (from the call and the country
file), `band`, `mode`, `hour`, `period` (the contest period, 0 without
periods), `serial`, `station`, `operator`, and every exchange field by its id.

`country` is the primary prefix of the country file entity (`K`, `VE`,
`DL`, `KH6`).

## Points

The first rule whose `when` holds gives the QSO's points; a rule without
`when` always holds. A QSO no rule matches scores 0, and a file without
`points` gives 1 point per QSO.

```yaml
points:
  - {when: {dest: {country: same}}, points: 0}
  - {when: {band: [160, 80, 40]}, points: 6}
  - {expr: 'max(1, ceil(qrb_km / 100))'}   # computed points
  - {points: 3}
```

Negative points make the QSO invalid.

## Multipliers

```yaml
multipliers:
  - name: Countries     # shown in summaries and windows
    kind: country       # see below
    per: band           # contest (default), band, mode, band_mode, period, ...
    skip: {dest: {call: {match: '/MM$'}}}     # these QSOs give no multiplier
    rules:              # replace the value; the first that holds applies
      - {when: {dest: {country: KH6}}, value: HI}
      - {when: {dest: {zone: '01'}}, use: country}   # none, country, prefix, call_area, list
    weight: {VE: 2}     # this multiplier counts twice
    bonus: 0            # bonus points per multiplier
    band_factor: {160: 2}
    country_if_empty: false   # empty field: the country is the multiplier
    quiet: false        # no "new multiplier" alert (not acted on yet)
```

| `kind` | Value |
|---|---|
| `country`, `continent`, `prefix`, `callsign`, `call_area` | from the worked call (WPX prefix rules for `prefix`) |
| `exchange` | the exchange field `field:` as received |
| `cq_zone`, `itu_zone` | the exchange field `field:` as a zone number |
| `list` | the exchange field `field:` looked up in `list` (aliases resolve to the id) |
| `expr` | the expression `expr:`; `field_value` is the exchange field `field:` (or `field: call`) |

`field:` defaults to the first exchange field.

## Multiplier list

```yaml
list:
  - {id: CT, name: Connecticut, aliases: [CONN], group: W1}
  - {id: ON, name: Ontario, valid_for: {dest: {country: VE}}}
```

## Messages

```yaml
messages:
  run: {f1: 'CQ TEST {mycall}', f2: '{rst_cut} {cq_zone}', ins: '{call} {f2}', plus: '{f3}{log}'}
  sp:  {f1: '{mycall}', f2: '{rst_cut} {cq_zone}'}
```

Keys: `f1`–`f7`, `ins`, `plus`. The names in braces are listed in
[COMMANDS.md](COMMANDS.md#message-placeholders); exchange field ids work
too. `exchange_or_serial` suits contests where the host country sends a
district and everyone else a serial.

## Export

```yaml
cabrillo:
  contest: 'CQ-WW-{mode}'    # CONTEST: header
  location: state            # LOCATION: from the station's state or exchange
  assisted: false            # leave out CATEGORY-ASSISTED
  qso: [freq, mode, date, time, mycall, rst, cq_zone, call, rst_rcvd, zone, transmitter]
adif:
  CQZ: '{zone}'              # extra ADIF fields; values use message names
livescore:
  contest: CQ-WW             # default: the Cabrillo name without the mode
  mults: [country, zone]     # multiplier types reported per multiplier
```

Cabrillo `qso` items: `freq`, `mode`, `date`, `time`, `mycall`, `call`,
`rst` (sent), `rst_rcvd`, `serial` (sent), `exchange_or_serial`, `exchange_or_itu_zone`, `cq_zone`, `itu_zone`,
`exchange`, `state`, `grid`, `grid4`, `name`, `power`, `class` (own station),
`transmitter` (only for multi-transmitter logs), `points`, `period`, and
exchange field ids (received).

## Expressions

`expr:` keys, `score` and `format` use the [expr language](https://expr-lang.org)
(`a == b`, `a in [...]`, `x matches "re"`, `c ? a : b`, `max`, `min`,
`ceil`, `floor`, `round`, `abs`, `upper`, `lower`, `trim`, `len` …). They
can read:

- `my.<field>` and `dest.<field>` as in conditions;
- `value` (points before a computed rule), `qrb_km` (distance to the
  worked station's grid), `field_value` (the field being formatted or the
  `expr` multiplier's field);
- in `score`: `points`, `qsos`, `mults`, `mult1`–`mult3`;
- helpers: `last_letter`, `number_letter`, `pad2`, `pad3`, `canada13`,
  `county_line`, `brazil_uf`, `oblast`, `ve_area`, `sarl_area`.

Names are checked when the file loads; a misspelt name is an error.

## How it runs

The loader (`internal/contest/yaml.go`, `lower.go`) turns a file into the
engine's key=value definition; expressions compile to programs
(`exprlang.go`). Where files are found and which one wins:
[CONTEST-FILES.md](CONTEST-FILES.md#where-openlog-finds-contest-files).

## Not in format 1

Check windows, call-history (`DB_FILE`) columns, QTC, multi-single rules,
EDI-specific settings, points tables and categories. Contests that need
them can't be fully described yet.
