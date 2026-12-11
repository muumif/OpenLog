# Contest files

A contest file tells OpenLog how a contest works: bands and modes, the
exchange, dupes, points, multipliers, function key messages and the
export formats. Contest files are YAML (format 1,
[CONTEST-FORMAT.md](CONTEST-FORMAT.md)), written for OpenLog from the
sponsors' rules and published under CC BY 4.0. 23 contests are built in
(`contests/*.yaml`), plus the general log (`general.yaml`) for everyday
logging.

The YAML loader translates each file into the engine's model
(`internal/contest.Definition`, a list of `KEY=value` pairs, `lower.go`),
so scoring, checks and exports are one code path. The engine keys are
listed under [Engine keys](#engine-keys) for contributors.

## Where OpenLog finds contest files

`contest.LoadLibraries` reads two sets, in this order; **the first
definition of a contest wins**:

1. `*.yaml` in `contests/` beside the settings file
   (`os.UserConfigDir()/openlog/contests`, `app.ContestDir`): your own
   contests, or a changed copy of a built-in one, without rebuilding.
2. The built-in `contests/*.yaml` (embedded with `go:embed`).

Two definitions are the same contest when their ids (the file name
without extension), names (`name:`) or `aliases:` match, ignoring case.
`Library.Find` looks a log's contest up by id, name and aliases, so logs
whose header names the contest differently (`CQWW`, `ESLLKV`,
`WAEDC RTTY` …) still open.

The built-in `contests/legacy/*.yaml` are kept only for older logs: when a
built-in contest is split or replaced, the former definition moves there.
`Library.Find` falls back to them, so logs made with them open and score
as before, but they are never offered for a new log, listed or matched to
calendar titles. `openlog validate` checks them too.

A file that fails to load is reported by `openlog validate` and left out;
it does not stop the others from loading.

The country files and call database the contests rely on are not contest
files: OpenLog downloads them into its data folder (`data/` beside the
settings file, or `-data`): `cty_wt_mod.dat` and `cty.dat` from
country-files.com, `master.scp` from supercheckpartial.com
(`internal/refdata`). The band plan is built in (`internal/band`).

## Built-in definitions

All were checked against the sponsors' rules on 2026-10-30 (`checked:`).

| File | Contest | Modes | Notes |
|---|---|---|---|
| `general.yaml` | General log | any | Not a contest (`general: true`): every band, no dupes ("worked before" instead), name and comment, one point per QSO; listed first |
| `9adx.yaml` | 9A DX Contest | CW, SSB | 9A stations send their county (station exchange), others their ITU zone (`{exchange_or_itu_zone}`); counties, ITU zones and countries per band and mode; 2 extra points per QSO 23:00–04:59 UTC |
| `aadx.yaml` | All Asian DX Contest | CW, SSB | Exchange is the operator's age; Asian stations count countries, others Asian prefixes |
| `aridx.yaml` | ARI International DX Contest | CW, SSB, RTTY | I/IS0 send their province (station exchange), others a serial; written from an older edition of the rules |
| `arrl-10.yaml` | ARRL 10-Meter Contest | CW, SSB | W/VE/XE send state or province, /MM their ITU region, others a serial; multipliers per mode |
| `arrl-160.yaml` | ARRL 160-Meter Contest | CW | W/VE send their ARRL/RAC section; DX work W/VE only |
| `arrl-fd.yaml` | ARRL Field Day | CW, SSB, DIG | Class and section; digital modes count as DIG (`mode_groups`); the power multiplier and bonus points are left to the entry form |
| `arrl-rtty-ru.yaml` | ARRL RTTY Roundup | RTTY | W/VE send state or province, others a serial |
| `arrldx.yaml` | ARRL International DX | CW, SSB | W/VE send state/province, DX send power; DXCC country list |
| `baltic.yaml` | Baltic Contest | CW, SSB | 80 m; QSO points only |
| `cq160.yaml` | CQ WW 160-Meter Contest | CW, SSB | |
| `cqwpx.yaml` | CQ WPX | CW, SSB | |
| `cqwpx-rtty.yaml` | CQ WPX RTTY | RTTY | |
| `cqww.yaml` | CQ World Wide | CW, SSB | |
| `cqww-rtty.yaml` | CQ World Wide RTTY | RTTY | |
| `cwt.yaml` | CWops CWT | CW | |
| `ea-majestad.yaml` | His Majesty The King of Spain Contest | CW, SSB | EA send their province (station exchange; EF0F sends SMR); DXCC country list |
| `es-kasivoti.yaml` | ES Käsivõtmevõistlus | CW | Periods, local start time |
| `es-ll-kv.yaml` | ES-LL-KV | CW, SSB | Periods |
| `es-open.yaml` | ES Open HF Championship | CW, SSB | Periods; ES call areas per band and mode |
| `euhf.yaml` | European HF Championship | CW, SSB | |
| `hadx.yaml` | HA DX Contest | CW, SSB | HA send their county (station exchange) |
| `helvetia.yaml` | Helvetia Contest | CW, SSB, RTTY, PSK | HB send their canton (station exchange); written from the 2021 rules |
| `iaru-hf.yaml` | IARU HF World Championship | CW, SSB | |
| `iota.yaml` | RSGB IOTA Contest | CW, SSB | |
| `jidx.yaml` | Japan International DX Contest (JIDX) | CW, SSB | JA send their prefecture, others their CQ zone (station exchange); phone logs export as JIDX-SSB, the sponsor's form is JIDX-PH |
| `nrau-baltic-cw.yaml` | NRAU-Baltic Contest CW | CW | The CW part, a contest of its own; DXCC country list; before 2.3.1 both parts were one contest, which logs made then keep (`legacy/nrau-baltic.yaml`) |
| `nrau-baltic-ssb.yaml` | NRAU-Baltic Contest SSB | SSB | The SSB part, a contest of its own; DXCC country list |
| `okom.yaml` | OK-OM DX Contest | CW, SSB | |
| `pacc.yaml` | PACC Contest | CW, SSB | PA send their province (station exchange); PA stations count call areas of large countries |
| `sac.yaml` | Scandinavian Activity Contest (SAC) | CW, SSB | DXCC country list |
| `spdx.yaml` | SP DX Contest | CW, SSB | DXCC country list |
| `stew-perry.yaml` | Stew Perry Topband Distance Challenge | CW | Distance points; the power bonus is left to the log checker |
| `ubadx.yaml` | UBA DX Contest | CW, SSB | ON send their section; others count EU countries only; the bonus points are left to the log checker |
| `wae.yaml` | Worked All Europe DX | CW, SSB | QSOs only: QTCs not supported yet |
| `wae-rtty.yaml` | Worked All Europe DX RTTY | RTTY | QSOs only: QTCs not supported yet |
| `wag.yaml` | Worked All Germany | CW, SSB | |
| `ww-digi.yaml` | World Wide Digi DX Contest | FT8, FT4 | Distance points |
| `yodx.yaml` | YO DX HF Contest | CW, SSB | YO send their county (station exchange); written from the 2020 rules |
| `yota.yaml` | YOTA Contest | CW, SSB | Received age 00 gives no points and no multiplier; 10-minute band rule for run stations |

A contest that is not here can be added as a YAML file in `contests/`
beside the settings file.

## Tools

```sh
./openlog contests [search]               # what is offered: id and name
./openlog validate [id]                   # compile every definition (or one); must report 0 with errors
go test ./internal/contest/ ./internal/app/   # shipped YAML compiles; TestDefinitionRules checks scores
```

The quickest way to try a file: put it in `contests/` beside the
settings file and run `validate`, then `new`, `import -format cabrillo`
and `score` on a few test QSOs.

## Engine keys

The engine's model is a list of `KEY=value` pairs that YAML definitions
are lowered into ([From YAML to engine keys](#from-yaml-to-engine-keys));
there is no text form to load. This reference lists the keys the engine
acts on; others are ignored (see
[Not acted on yet](#not-acted-on-yet)).

### Values

- Keys are upper case. **Repeated keys** keep every value in order. Keys
  that are lists of rules (`POINTS_FIELD_BAND_MODE`, `POINTS_CALC_F`,
  `MULTn_EXCEPTION`, `FIELD_x_RGX_CHECK`, `ADIF_KEYS`, `MODE_GROUP` …) use
  all of them; any other key uses the last one.
- **Lists** inside a value are separated by `;` (`BANDS=160;80;40`).
- **Booleans**: `YES`/`NO` (also `TRUE`/`FALSE`, `1`/`0`, `ON`/`OFF`).

### Multiplier list

The YAML `list:` becomes `Definition.MultList`: per entry an id, accepted
aliases, a description, a group (e.g. a call area) and an optional
condition. Ids are compared upper case; an input matching an id or one of
its aliases resolves to the id. The condition is evaluated per QSO, so
own-station (`SOURCE->`) and worked-station (`DEST->`) fields both work.

### Conditions

Most rule keys take a condition. Forms:

| Form | Holds when |
|---|---|
| `ALL` or empty | always |
| `SCOPE->FIELD:regex` | the field matches the regex |
| `FIELD:regex` | short for `DEST->FIELD:regex` |
| `SCOPE->FIELD:SCOPE2->FIELD2` | the two fields are equal |
| `FX(name)` | the named expression is true (see [Expressions](#expressions)) |
| `!` before any of these | negation |

**Scopes**: `SOURCE` and `CONFIG` are your own station (both read the
same values), `DEST` is the worked station and the QSO.

**Own-station fields**: `CALL`/`CALLSIGN`, `DXCC` (country file prefix,
or the DXCC set in the station settings), `CONT`, `CQZONE`, `ITUZONE`
(settings, else country file), `WPX`, `PFX_AREA` (country prefix plus
call area digit, `SM7`), `EXCHANGE` (sent exchange), `STATE`, `GRID`,
`CLASS`, `CATEGORY`, `OVERLAY`, `POWER`, `MODE`, `STATION`, `OPNAME`,
`ARRLRR`.

**Worked-station / QSO fields**: `CALL`/`CALLSIGN`, `DXCC` (`-` when the
call is not in the country file), `CONT`, `CQZONE`, `ITUZONE`, `WPX`,
`PFX_AREA`, the exchange fields `RCVD`, `RECINFO`, `RECINFO2`,
`RECINFO3`, `MODE` (contest mode), `BAND`, `TIME_HOUR` (UTC, `07`),
`NR` (sent serial), `STN`, `OPERATOR`, `PERIOD`. Unknown names read as
empty.

**Regexes** are .NET syntax. OpenLog compiles them with Go's `regexp`
and falls back to a .NET-compatible engine (`regexp2`) for lookarounds
and backreferences. A pattern without any regex characters is a prefix
match: `DXCC:TA` matches `TA` and `TA1`. Matching is not anchored
otherwise, so write `^…$` for a whole-value match.

Rule keys split their values at `;`, so a condition cannot contain `;`.

### Contest information

| Key | Meaning |
|---|---|
| `CONTESTNAME` | Name shown in lists and stored in log headers (default: the id) |
| `CONTESTGROUP` | Group in the contest list |
| `GENERAL_LOG` | `YES`: a general log, not a contest (`Definition.General`): listed first, no contest category in the new-log form, "worked before" on the entry line, no contest fields in ADIF |
| `CONTESTWEB`, `CONTESTRULES` | Home page, rules URL |
| `BANDS` | Contest bands (`160;80;40;20;15;10`, `6`, `2`, `70CM` …); QSOs on other bands are invalid |
| `MODES` | Contest modes; QSOs in other modes are invalid |
| `MODE_GROUP` | `GROUP;mode;mode…`: radio modes that count as `GROUP`, e.g. `PH;SSB;AM;FM`. Without it a radio mode maps to the contest mode of the same family (CW, phone, RTTY, digital) |
| `DXCC_DB_USE_ARRL_LIST` | `YES`: DXCC entities only, without the WAE list's extra countries |
| `MIN_OFF_TIME` | Shortest off time in minutes (statistics and the contest clock; default 60) |
| `SELF_SPOT_ALLOWED` | `YES` enables spotting yourself to the cluster |

### Dupes and serial numbers

| Key | Meaning |
|---|---|
| `DOUBLE_QSO` | When a repeat QSO is a dupe (default `PER_BAND`). The value is read by its parts: `PERIOD`, `BAND`, `MODE`, `RCVD`, `RECINFO` add that to the dupe key, `SLASH` keeps `/P` etc. as a different station, a `_DAY` suffix allows one QSO per UTC day, `MINUTE_DIFFERENCE` allows a repeat after `DOUBLE_QSO_MINUTE_DIFFERENCE` minutes. `ALL` (nothing added) is once per contest; `NONE` is never a dupe. Examples: `ALL`, `PER_BAND`, `PER_BAND_MODE`, `PER_PERIOD_BAND`, `PER_BAND_MINUTE_DIFFERENCE` |
| `DOUBLE_QSO_MINUTE_DIFFERENCE` | Minutes for `MINUTE_DIFFERENCE` |
| `DOUBLE_QSO_MODE_CHECK` | `YES` adds the mode to any rule |
| `SLASH_MULTIPLE_QSOS` | `YES`: K1ABC and K1ABC/P are different stations |
| `QSO_NUMBER` | Sent serial counting: `ALL` (default), `PER_BAND`, `PER_MODE` |
| `INITIAL_SERIAL_NUMBER` | First serial sent (default 1) |

### Band changes

| Key | Meaning |
|---|---|
| `BAND_CHANGE_MIN_TIME` | Minutes a station stays on a band, from its first QSO there |
| `BAND_CHANGE_PER_HOUR` | Band changes allowed per clock hour |
| `BAND_CHANGE_RUNNING_ONLY` | `YES`: only while running (CQ) |
| `BAND_CHANGE_CATEGORIES` | `;`-separated operator categories the rule is for; all when absent |

### Contest clock

| Key | Meaning |
|---|---|
| `CONTEST_START` | `;`-separated UTC starts: `SAT 00:00` for a weekday, `10:00` for any day (contests on set dates) |
| `CONTEST_LENGTH` | Contest length in minutes (also for periods) |
| `OPERATING_TIME_MAX` | `;`-separated `CATEGORY:minutes`, e.g. `SINGLE-OP:2160`; `ALL` for every category |

Contests with periods (`PERIOD_AUTOSWITCH`) get a clock from `CONTEST_FIRST_HOUR` and their length without `CONTEST_START`.

### Periods

| Key | Meaning |
|---|---|
| `PERIOD_AUTOSWITCH` | `YES` turns periods on; without it every QSO is in period 0 |
| `PERIOD_LENGTH` | Period length in minutes |
| `PERIOD_NUMBER` | Number of periods; `0` (or `CALC_FROM_TIME`): `CONTEST_LENGTH` / `PERIOD_LENGTH` |
| `CONTEST_LENGTH` | Contest length in minutes |
| `CONTEST_FIRST_HOUR` | UTC start hour; `-1`: the contest starts at the full hour of the first QSO |
| `PERIOD_ALIGN` | `YES` with `CONTEST_FIRST_HOUR=-1`: start at the period boundary before the first QSO instead (written by the YAML loader for local-time starts) |

QSOs after the last period count in the last period.

### Exchange fields

A QSO has up to four received fields, the slots `RCVD`, `RECINFO`,
`RECINFO2` and `RECINFO3`. Each is configured with
`FIELD_<slot>_<setting>`; a slot is used when it has `_TYPE` or `_NAME`.

| Setting | Meaning |
|---|---|
| `_NAME` | Column caption (default: the slot name) |
| `_TYPE` | `NR` (serial), `CQZONE` (1–40), `ITUZONE` (1–90), `GRID`, `GRID4`, `MULT` (a list value), `NAME`, `CUSTOM` (free text), `NOTE` (free text kept as typed: spaces and lower case), `CONT`. Or by condition: `DXCC:^(K\|VE)$=MULT;!DXCC:^(K\|VE)$=NR` (first match; with no match the field is not used for this QSO) |
| `_MANDATORY` | The QSO is invalid without it |
| `_NUMERIC` | Numeric field: with type `NR`, a value that is not a number makes the QSO invalid |
| `_COPY` | Prefill from an earlier QSO with the same station |
| `_MAX_LENGTH`, `_MIN_LENGTH` | Input length |
| `_VISIBLE` | `NO` hides the column (default `YES`) |
| `_RGX_CHECK` | Validity check. Each line is a `;`-separated list of alternatives, one of which must hold; every line must hold. An alternative is a condition, or a bare regex for this field. `DEST->RCVD:CUSTOM_MULT_LIST` stands for "an id or alias of the multiplier list" |
| `_FORMAT_FX` | Expression that rewrites the value when the QSO is logged (`$FIELDVALUE` is the input) |

Before `_FORMAT_FX`, zones are padded to two digits and serials lose
leading zeros.

Columns for the sent report and serial and the score columns are switched
with `FIELD_RST_VISIBLE` / `FIELD_SENT_VISIBLE` (both needed for the
report columns), `FIELD_NR_VISIBLE` (sent serial, default off),
`FIELD_PTS_VISIBLE` and `FIELD_MULT_VISIBLE`.

### Points

| Key | Meaning |
|---|---|
| `POINTS_TYPE` | `CALC` (default): rule lines below. `QRB`: distance in km between your grid and the received grid (rounded; a type containing `GRIDP2` adds 2) |
| `POINTS_FIELD_BAND_MODE` | `own;worked;band;mode;points[;extra]`: own- and worked-station conditions, band and mode regexes (`ALL` for any), points, optional extra condition. **The first line that matches gives the points.** No line matches: 0. No lines at all: 1 point per QSO |
| `POINTS_CALC_F` | `condition;expression[;band][;guard]`: the first line whose condition, band regex and guard expression hold replaces the points with the expression. It can read `VALUE` (points so far) and `QRB` (km) |
| `POINTS_BAND_BONUS` | `band;factor`, repeated: multiplies the points on that band |

Negative points make the QSO invalid.

### Multipliers

Up to three, `MULT1_…` to `MULT3_…`; a multiplier exists when it has
`_TYPE`.

| Setting | Meaning |
|---|---|
| `_TYPE` | `DXCC`, `CONT`, `WPX`, `CALLSIGN`, `PFX_AREA` (from the call), `CQZONE`, `ITUZONE` (a zone number from a field), `CUSTOM` (a field resolved through the multiplier list), `FIELD`, `HQ` (a field as received), `FX` (`_FX` expression) |
| `_FIELD` | Where the value comes from: `FROM_DXCC`, `FROM_WPX`, `CALLSIGN`, or an exchange slot. Default: `FROM_DXCC` for `DXCC`/`CONT`, `FROM_WPX` for `WPX`, `CALLSIGN` for `CALLSIGN`, else `RCVD` |
| `_COUNT` | Counted once per `ALL` (default) or `PER_BAND`, `PER_MODE`, `PER_BAND_MODE`, `PER_PERIOD`, `PER_PERIOD_BAND` … (read by parts like `DOUBLE_QSO`) |
| `_DISPLAY` | Name in the summary and windows |
| `_EXCEPTION` | `condition;action`, repeated; the first whose condition holds applies. Actions: `NONE` (no multiplier), `VALUE:x`, `DXCC`, `PFX_AREA`, `WPX`, `CUSTOM_MULT_LIST` (resolve through the list) |
| `_FX` | Expression for `FX` multipliers: `$FIELDVALUE` is the field, `$CALLSIGN` the call; empty means no multiplier |
| `_REPEAT` | `VALUE[n];…`: that value counts as a new multiplier up to n times per scope |
| `_MULTIPLIER` | `value;weight`, repeated: that value counts `weight` times |
| `_BAND_BONUS` | `band;factor`, repeated: multipliers on that band count `factor` times |
| `_BONUS` | Bonus points per multiplier |
| `_ADD_DXCC` | `YES`: an empty field gives the country as the multiplier |

An exchange field used as a multiplier is resolved through the list when
there is one (except for `FIELD` and `HQ`); a value not in the list
still counts as received.

### Score

| Key | Meaning |
|---|---|
| `MULT_SUM` | `NO`: the score is the points (plus bonuses), multipliers are shown but do not multiply |
| `SCORE_TOTAL_FX` | Score expression. Reads `$FIELDVALUE.Points`, `$FIELDVALUE.QSO`, `$FIELDVALUE.Mult` (all multipliers), `$FIELDVALUE.Mult1`–`Mult3` |
| `SCORE` | Summary rows: `BY_BAND` (default), `BY_MODE`, `BY_BAND_MODE`, `BY_PERIOD`, `BY_PERIOD_BAND`, `BY_PERIOD_MODE`, `BY_PERIOD_BAND_MODE` |

Otherwise the score is points × (sum of all multipliers) + bonuses.

### Function key messages

`CW_MESSAGE_1` … `CW_MESSAGE_7`, `CW_MESSAGE_INS`, `CW_MESSAGE_PLUS` are
the run (CQ) messages; `SP_CW_MESSAGE_…` the search-and-pounce ones (each
falls back to the run message). Messages edited in the program are stored
in the log and override these.

Messages are plain text with `{name}` placeholders (`{mycall}`, `{call}`,
`{serial}`, `{log}`, `{f1}` …, and exchange field ids); the full list is in
[COMMANDS.md](COMMANDS.md#message-placeholders). The YAML `messages:` are
checked and copied as they are (see `lower.go`).

### Export and services

| Key | Meaning |
|---|---|
| `CABRILLO_CONTEST_NAME` | `CONTEST:` header; `{MODE}` becomes CW, SSB … |
| `CABRILLO_LINE` | `;`-separated items of a `QSO:` line (below) |
| `CABRILLO_QTC_LINE` | Items of a `QTC:` line |
| `CABRILLO_LOCATION_FIELD` | `STATE` or `EXCHANGE`: where `LOCATION:` comes from |
| `CABRILLO_LOCATION` | Fixed `LOCATION:` value |
| `CABRILLO_ASSISTED_DISABLED` | `YES` leaves out `CATEGORY-ASSISTED:` |
| `ADIF_KEYS` | `FIELD;value[;condition…]`, repeated: extra ADIF field, written when all conditions hold; the value uses message variables |
| `LIVESCORE_CONTEST_NAME` | Contest name for score servers (default: the Cabrillo name without the mode) |
| `LIVESCORE_MULT` | Multiplier types reported per multiplier, e.g. `COUNTRY;ZONE`; `NONE` skips one |

`CABRILLO_LINE` items: `FREQ`, `MODE`, `DATE`, `TIME`, `MYCALL`, `CALL`,
`SENT` (report sent), `RCVD1` (report received), `RCVD`/`RCVD2`,
`RECINFO`…`RECINFO3` (received exchange), `NR` (sent serial), `STN`
(transmitter), `PTS`, `PERIOD`, `MYCQZONE`, `MYITUZONE`, `PREV_RCVD`,
`PREV_RECINFO` (from the previous QSO with the station), `SLASH`,
`NOTHING`, and any message variable name (`EXCHANGE`, `STATE` …).
Modifiers:

| Item | Output |
|---|---|
| `NAME` | the value, space-separated from the next |
| `NAME*` | glued to the next item |
| `(NAME)` | left out when empty |
| `'TEXT` | literal text |
| `NAME{F=L,10,}` / `NAME{F=R,3,0,4}` | left / right aligned to 10 / 3 characters, padded with space / `0`; a fourth number pads the column to that width |
| `*RGX:condition>>A/B` | item A when the condition holds, else B |
| `*SP>A/B` | item A when your own country prefix is `SP`, else B |

### Call history and guesses

| Key | Meaning |
|---|---|
| `PREFILL_ALLOWED` | `NO` turns prefill (from earlier QSOs in the log) off |
| `SCP_DATABASE_DISABLE` | `YES`: no super check partial database |

### Expressions

Values of `*_FX` keys, `POINTS_CALC_F` expressions and `FX(…)` conditions
are the names of expr-lang programs the YAML loader compiled into
`Definition.Programs` (see [CONTEST-FORMAT.md](CONTEST-FORMAT.md#expressions)).
`Definition.CompileExpr` looks the name up, so engine code never needs to
know the expression language.

### Not acted on yet

`MULTn_NO_ALERT` (YAML `quiet`) and `FIELD_x_SLASH_ALLOWED` (YAML `slash`)
are written but nothing reads them yet. Any key not listed on this page is
ignored.

## From YAML to engine keys

For contributors extending the YAML format: `internal/contest/lower.go`
writes these keys.

| YAML | Engine keys |
|---|---|
| `name`, `group`, `web`, `rules` | `CONTESTNAME`, `CONTESTGROUP`, `CONTESTWEB`, `CONTESTRULES` |
| `general: true` | `GENERAL_LOG=YES` (and `DOUBLE_QSO=NONE` unless `dupes` is given) |
| `bands`, `modes` | `BANDS`, `MODES` |
| `country_list: dxcc` | `DXCC_DB_USE_ARRL_LIST=YES` |
| `dupes`, `dupe_window`, `portable_distinct` | `DOUBLE_QSO`, `DOUBLE_QSO_MINUTE_DIFFERENCE`, `SLASH_MULTIPLE_QSOS` |
| `min_off_time`, `first_serial` | `MIN_OFF_TIME`, `INITIAL_SERIAL_NUMBER` |
| `schedule` | `CONTEST_START`, `CONTEST_LENGTH`, `OPERATING_TIME_MAX` |
| `band_changes` | `BAND_CHANGE_MIN_TIME`, `BAND_CHANGE_PER_HOUR`, `BAND_CHANGE_RUNNING_ONLY`, `BAND_CHANGE_CATEGORIES` |
| `periods` | `PERIOD_NUMBER`, `PERIOD_LENGTH`, `CONTEST_LENGTH`, `CONTEST_FIRST_HOUR` (`-1` and `PERIOD_ALIGN` without `first_hour`), `PERIOD_AUTOSWITCH=YES` |
| `sent` | `FIELD_RST_VISIBLE`, `FIELD_NR_VISIBLE` |
| `exchange[0..3]` | `FIELD_RCVD_*`, `FIELD_RECINFO_*`, `FIELD_RECINFO2_*`, `FIELD_RECINFO3_*`; `check`/`in_list` → `_RGX_CHECK`, `format` → `_FORMAT_FX` |
| `points` | `POINTS_TYPE=CALC`, `POINTS_FIELD_BAND_MODE` (value rules), `POINTS_CALC_F` (`expr` rules) |
| `band_factor` | `POINTS_BAND_BONUS` |
| `multipliers[0..2]` | `MULT1_*` … `MULT3_*`; `skip` → `_EXCEPTION=…;NONE`, `rules` → `_EXCEPTION` |
| `list` | the multiplier list |
| `score`, `score_by` | `MULT_SUM=NO` / `SCORE_TOTAL_FX`, `SCORE` |
| `messages.run`, `messages.sp` | `CW_MESSAGE_*`, `SP_CW_MESSAGE_*` |
| `cabrillo` | `CABRILLO_CONTEST_NAME`, `CABRILLO_LOCATION_FIELD`, `CABRILLO_ASSISTED_DISABLED`, `CABRILLO_LINE` |
| `adif`, `livescore` | `ADIF_KEYS`, `LIVESCORE_CONTEST_NAME`, `LIVESCORE_MULT` |
