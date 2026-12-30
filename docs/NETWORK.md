# Multi-op network

A multi-op station runs one **OpenLog server**, and each operating
position runs **openlog-desktop** connected to it. The server keeps the
master log, hands out serial numbers, connects to the DX clusters and
passes their spots on, and keeps the network chat. Each station keeps
its own copy of the log and goes on logging when the server can't be
reached. What it logged in the meantime goes up when the server is back.

| Program | What it is |
|---|---|
| `openlog-server` | the server with no window, configured from a web admin page (default `http://127.0.0.1:8074`) or from `server.json`; pure Go (`CGO_ENABLED=0`), so it also runs on a Raspberry Pi |
| `openlog-server-desktop` | the same server with a window (Log, Network, Clusters, Stations and Chat tabs) |
| `openlog-desktop` | the station: finds servers on the LAN, or connects by address |

Both server front ends sit over one engine (`internal/server`). They
only present what the engine does.

## Running a server

```sh
openlog-server new -contest CQWPX -call K1ABC      # create the master log
openlog-server                                     # serve it; admin page at http://127.0.0.1:8074
openlog-server -admin 0.0.0.0:8074 -no-serve       # admin page for the whole LAN; start serving from it
openlog-server-desktop                             # or the same with a window
```

The configuration is `server.json` in the user config directory
(`openlog/server.json` beside the logger's `settings.json`):

| Key | Meaning |
|---|---|
| `name` | shown to the stations (chooser, Network window) |
| `log` | the master log (`.opl`) |
| `listen` | TCP address, default `:9888` |
| `discovery` | answer LAN discovery probes (UDP 9888) |
| `auto_start` | start serving when the program starts (the window version; the headless one always serves an open log unless `-no-serve`) |
| `clusters` | `[{node, login_call, enabled}]`: any number of DX clusters at once; `node` is a built-in name (`cluster.Nodes`, the same list as the logger's Settings → Cluster) or `host:port`, and `login_call` defaults to the log's callsign |
| `spot_age_min` | how long a spot stays on the band maps |
| `hide_spot_modes` | mode groups whose spots are not passed on: `CW`, `PH` (phone), `RY` (RTTY), `DG` (FT8, FT4, PSK and other data modes); empty or missing passes all. Set in the Clusters tab's settings menu |
| `radio_from` | paired stations, `{"RUN2": "RUN1"}`: RUN2 follows the frequency and mode of RUN1's radio. Set in the Stations tab |
| `livescore`, `auto_backup` | live score reporting and backups of the master log. While a station is connected it doesn't report a live score of its own. |
| `admin_addr` | the web admin page (headless server) |
| `data_dir`, `log_dir` | the downloaded reference files, and where new logs go (default `Documents/OpenLog Server`) |
| `check_updates` | ask GitHub at start whether a newer OpenLog is out, shown under the header and in the program's log (default on; Network tab) |

The password is never written to `server.json`. It is kept in the system
credential store (service "OpenLog", account `server-password`).

The admin page only answers requests whose `Host` is an IP address or
`localhost`, and it refuses cross-origin requests. It has no password of
its own, so anyone who can reach the address can run the server. The default address
`127.0.0.1:8074` keeps it on the server's own computer. Put it on the
LAN (`-admin 0.0.0.0:8074`) only on a network you trust.

## Joining from a station

While the log chooser is open, openlog-desktop sends a discovery probe
every 2 s. Servers that answered within the last 6 s are listed above
"Open a log", showing the server's name, contest, number of stations,
number of QSOs, and a lock when a password is needed. **Connect to
server…** takes an address (`192.168.1.10`, or `host:port`) for a server
discovery doesn't reach, such as one on another subnet or behind a
firewall that drops broadcasts.

On the first join, the station creates its copy of the server's log as
`<log folder>/network/<LOG>-<epoch>.opl`, with the server's contest and
station data. Joining the same server log again reuses that copy. The
station's ID (Settings → Network and services → Station ID, by default made from the
computer's name) must be unique among the connected stations. The
password a server accepted is kept in the credential store (account
`network:<epoch>`), so the station doesn't ask again.

While a station is connected:

- The station data is read-only, because the server owns the log header.
- The Network window (View → Network, Alt+J) shows the stations, the
  chat, any conflicts, and the connection state. A chat line from
  another station lights the chat once.
- The station connects to no cluster itself: the server does, for every
  station. The Cluster window shows the server's clusters and their
  state, and their feed; its command line goes to the server's first
  cluster. Connecting to a cluster (the Spots menu, the window) is
  greyed out.

Call-field commands: `ONLINE` connects again, `OFFLINE` disconnects
while logging goes on, `SYNCALL` compares the whole log with the
server's, and `NETWORK` opens the connect dialog
([COMMANDS.md](COMMANDS.md)).

macOS asks once whether OpenLog may use the local network. Discovery
needs that permission. Connecting by address works either way.

### Pairing stations

Two operators can share one radio, for example RUN1 with the radio's CAT
and RUN2 beside it without. In the server's Stations tab, under **Radio
pairing**, enter RUN2 and the station it follows, RUN1. From then on RUN2
shows RUN1's frequency and mode in its entry line and logs with them.

- Only frequency and mode are shared, one way. RUN2 cannot tune the radio.
- RUN2 must have no radio 1 of its own in its settings: its own radio
  comes first.
- Only radio 1 is followed. When RUN1 works two radios (SO2R or SO2V),
  RUN2 follows RUN1's radio 1.
- RUN1 must have a radio that answers. A frequency typed at RUN1 without a
  radio is not passed on.
- A frequency typed at RUN2 stays until RUN1's radio moves.
- When RUN1 or the server goes offline, RUN2 is warned and keeps the last
  frequency and mode.
- Several stations can follow the same one. The pairs are kept in
  `server.json`; a station need not be connected to be paired.

Paired stations are **partners**, both ways: RUN1 and RUN2 each see the
call the other is typing, on a line `P: RUN2 W1AW` between the log and
the entry line. A station with several partners shows them all. Only the
call field is shared, as it is typed, and an emptied field clears it at
the partner. A QSO being edited in the entry line is not passed on. A
station that has its own radio keeps it, so pairing two stations with
radios only makes them partners.

RUN2 needs version 2.5 or later; RUN1 can be older. Seeing each other's
call needs 2.5 or later on the server and on both stations.

## Ports

| Port | Use |
|---|---|
| TCP 9888 | stations ↔ server (`listen`) |
| UDP 9888 | discovery: a station sends `OPENLOG?` to the broadcast address of each of its networks (and to 127.0.0.1). Each server answers the sender directly with a JSON `ServerInfo`, so several stations on one computer can all search at once. |
| TCP 8074 | web admin page of `openlog-server` (`127.0.0.1` by default) |

## Protocol

JSON lines over TCP, one `network.Message` per line, with the kind in
`k`. Go turns off Nagle's algorithm on TCP connections by default, so a
message leaves as soon as it is written. On loopback a QSO reaches the
other station in about 3 ms. Each connection has one writer goroutine
and a queue of 4096 messages. If a peer reads too slowly and the queue
fills, the connection is closed rather than messages being dropped.
The station then reconnects and catches up. Lines are limited to
16 MiB. Both ends send `ping` every 5 s, and a connection that stays
silent for 15 s is taken as lost. A station reconnects with a backoff
that starts at 1 s and doubles up to 10 s.

The message kinds and their fields are listed in
`internal/network/message.go`. The protocol version is `Proto = 2`, and
a server rejects any other version.

### Handshake

```
S → C  challenge {proto, nonce, auth}             nonce: 16 random bytes, fresh per connection
C → S  hello     {proto, stn, client, op, mac}    mac = hex HMAC-SHA256(password, nonce + "|" + stn)
S → C  welcome   {server, header, chat, stations, clusters} or reject {reason}, then close
```

`client` is a random ID of the station's copy of the log, kept in its
`.sync.json`. It stays the same when the operator changes the station
ID, so the server replaces the station's entry under its old ID instead
of listing both. It also tells a station reconnecting before its old
link timed out (the old link is closed) from a different station using
the same ID (refused).

A station is rejected for a wrong or missing password, a different
protocol version, a station ID that is already connected, or when the
server has no log open. The station's operator is told why. For the last
two reasons it goes on trying; for the others it stays offline until
`ONLINE`, or until it joins again with the right password. The welcome carries the server's `epoch` (which
identifies its log), the log header, and the last 200 chat lines (without the
private ones between other stations).

### Ordering: server sequence numbers

The server orders changes; client clocks are never compared. Operating
positions' clocks are often wrong, and a QSO's time is the contact time,
not the time of its last edit.

- The server's log has one counter that only goes up, `seq`, and an
  `epoch`, a random ID created along with its journal.
- Every accepted change (`qso_put` or `qso_del`) gets the next `seq`,
  which becomes that QSO's revision (`rev`).
- `Timestamp` travels with the QSO for information only.
- A QSO's note travels with it, with the station that wrote it and when
  (`note`, `note_by`, `note_time`; left out when there is none), so the
  server and every station add the same row to their notes file. A
  station older than 2.5.0 doesn't know notes: when it edits a QSO with
  one, the note is removed.
- A QSO's place in the contest recorder's files does not travel: the
  recordings are on the station that logged it, which keeps its tag
  when the server sends the QSO back.

```
C → S  qso_put  {qso, base}       base: the rev the edit was made from (0 for a new QSO)
C → S  qso_del  {guid, base}
S → C  ack      {guid, rev, seq}  to the sender; seq 0 means nothing changed (the same content again)
S → C  change   {seq, by, guid, qso | del}            to every other station
S → C  refused  {guid, reason}    not saved (log file locked, disk full): the station keeps it and sends it again
S → C  conflict {guid, change}    base ≠ the server's rev: the server's version, which the station takes
```

How the server decides:

- A change whose `base` matches the QSO's current `rev` is accepted.
- A put for a GUID the server doesn't know is an add.
- A delete for a GUID it doesn't know is acked and does nothing.
- An edit made from an older copy gets `conflict`. The station takes the
  server's version and lists the conflict in the Network window, where
  **Re-apply** sends the station's edit again on top of the server's
  version.

The server assigns a `seq` and queues its `ack` and `change` messages
under one lock, so every station sees sequence numbers in increasing
order. A station that sees a gap (`seq` > last + 1) asks to resume.

Writes are made in this order: first the SQLite log, then a line in the
journal, then the ack. A change the server has acknowledged is
therefore on disk. If either write fails, nothing is acknowledged: the
server sends `refused` and shows a warning, and the station keeps the
change as pending, warns its operator and sends it again after 3 s.
Sending a change again is always safe. Stations older than this message
ignore it and send the change again when they next connect.

A journal that was closed in order ends with a `clean` line. Without it
(a crash, a power cut) the server skips 1000 sequence numbers when it
opens the log: should the disk have lost the journal's last lines, no
number a station has already seen is used again.

### Catching up

```
C → S  resume  {epoch, seq}       send everything after seq
C → S  digest  {revs: [{g, r}]}   full repair: every QSO the station holds and its rev
S → C  catchup {changes, want, seq, spots}
```

On reconnect, a station sends `resume` with the last `seq` it saw. The
server answers with the latest version of each QSO changed since then,
deletes included as tombstones. The station then sends its own changes
that the server hasn't acknowledged, each as an ordinary `qso_put` or
`qso_del` with its `base`.

The first `catchup` after connecting also carries `spots`: every spot
the server passed on in the last 30 minutes (or the spot age, when that
is shorter), oldest first, the latest of each call on each band. The
station's band map therefore starts full, and spots age by their own
time. The station receives later spots live.

An edit window remembers the QSO it was opened on. If another station's
change arrives before the operator saves, the edit is not saved over it:
the operator sees what the QSO is now and can save again to replace it.

Changes that a station sends faster than the server stores them (a station
back from offline) are stored up to 100 at a time: one write of the log and
one of the journal, and then the `ack` for each. The other stations store
the changes they are sent in the same way.

A station that cannot store the server's changes (its log file is locked,
the disk full) warns its operator and does not count them as received: it
asks for them again after 3 s, from the last one it stored.

A catch-up of more than 20,000 changes comes in several `catchup`
messages, all but the last with `more` set, so that none exceeds the
line limit. Should the link drop in between, the station starts over
from its old `seq`. Stations before 2.4 do not know `more` and need the
new version for logs of that size.

`digest` is the repair path. It is used:

- by `SYNCALL`
- when the station's copy has no sync state
- when the epoch differs because the server started a new journal

The server answers with every QSO the station is missing or holds an
older revision of, and `want` lists the QSOs the server has never seen,
which the station then sends.

### Presence, chat, spots, numbers

```
C → S  info        {info}           band, mode, freq_hz, op, run, tx: when it changes, at most twice a second;
                                    band2, mode2, freq_hz2, run2, tx2: the second radio of a station working two
S → C  stations    {stations}       everyone, with QSO counts and last seen; radio_from: the station whose radio it follows
both   chat        {chat}           to: "" is everyone; the server keeps it and passes it on
S → C  spot        {spot}           from the server's clusters (source: the node), or from another station
C → S  spot        {spot}           a station's own spot: to the server's clusters and the other stations
S → C  cluster_line {node, text}    the server's cluster output
S → C  clusters    {clusters}       the state of the server's cluster connections [{node, state}], when one changes; also in the welcome
C → S  cluster_cmd  {node, text}    a command for one cluster ("" is the first connected one but the RBN)
C → S  nr_req      {band, mode, req}
S → C  nr          {req, nr}
C → S  typing      {text}           the call field as it changes, at most every 150 ms, the latest only
S → C  typing      {stn, text}      to that station's partners only; also each partner's on connecting
```

Frequencies travel as whole Hz (`freq_hz`), never as floats. Every end
therefore holds exactly the same number, and band maps and dupe checks by
frequency agree.

Spots heard from several clusters are passed on once. The same call is
not repeated within 2 minutes unless it moved by 500 Hz or more.

The spot filter (`hide_spot_modes`) applies to every spot the server
passes on, from the clusters and from the stations, and to the recent
spots sent on connecting. A station's own spot of a left-out mode still
goes to the cluster node. A spot's mode is the first mode word in its
comment (`CW`, `SSB`, `FT8`, `RTTY` …), otherwise the band plan's mode at
its frequency (`cluster.SpotMode`). A spot of unknown mode, between
band-plan segments with no mode word, always passes. A networked
station's band map is not filtered again: the server's filter decides.

Serial numbers come from the server, one counter per serial key of the
contest (per band and/or mode where its rules number that way). Each
station keeps one number reserved per key and entry line and asks for
the next one when it logs with it, so logging never waits for the
network. A station working two radios asks for a second number when its
line 2 first needs one, so its two lines never send the same number. A number that
is reserved but never used (because the station disconnects or the
entry is wiped) is skipped, as usual in multi-op. With no number
reserved, for example while offline, the station counts from its own
copy of the log.

## Files

| File | Where | What |
|---|---|---|
| `server.json` | user config `openlog/` | server configuration (no password) |
| `spots.json` | beside `server.json` | the spots of the last 30 minutes, saved every minute and on exit, so a restarted server still has them for stations that connect |
| `openlog-server.log` | beside `server.json` | log output of `openlog-server-desktop`; the previous run's is kept as `openlog-server.old.log` |
| `<log>.journal.jsonl` | beside the master log | first line `{epoch, seq}`, then one `{seq, guid, del}` per change, deletes included; `{clean}` at the end when it was closed in order |
| `<log>.lock` | beside the master log | locked while a server has the log open, so that a second server refuses it; the lock goes with the program, also after a crash |
| `<log>.chat.jsonl` | beside the master log | the chat, one message per line of at most 1000 characters |
| `<log>.notes.csv` | beside every log: the master log, each station's copy, and each backup | the notes on QSOs, a row per change: `time_utc, station, qso, call, band, mode, note, guid`. The last row of a GUID is that QSO's note; an empty note removes it |
| `<log>_auto_<time>.opl` | the backup folder, or beside the master log | automatic backups, made when the log changed: the newest 24 are kept, and the last of each hour before; other files, such as copies made by hand, are never deleted. A deleted backup's notes file goes with it |
| `<copy>.sync.json` | beside a station's copy | `epoch`, `client`, last `seq`, every QSO's `rev`, and the changes not yet acknowledged |
| `<copy>.sync.jsonl` | beside a station's copy, while it is open | what changed in `.sync.json` since it was written, a line per save: `{gen, last_seq, set: [{guid, rev, pending}]}`. Lines whose `gen` is not that of `.sync.json` are out of date. It is folded into `.sync.json` every 1000 lines and when the log is closed |

The journal is a separate file and not a table in the log. The log stays
in the SQLite format shared with `.dxn`/`.dxl`. When a log is opened, its
journal is compacted to the latest line per QSO and brought in line
with the log:

- A QSO the journal doesn't know gets a `seq`. This happens when the log
  was logged single-op before it was served, or was edited elsewhere.
- A journalled delete that the log still holds is carried out.
- A QSO in the journal that the log no longer holds becomes a tombstone.

A `.dxn` or `.dxl` log is served from an `.opl` copy beside it, and the
original stays unchanged. Servers before 2.4 wrote the `.dxn` itself: its
journal and chat are copied too, so the stations carry on with their
copies.

A log with no journal starts a new epoch, and stations that join it
repair their copies through the digest.

If the sync file is lost, every QSO in the station's copy with no known
`rev` is treated as not yet sent, and the digest repairs the rest.

## Security

The password keeps an unknown station from joining by accident, or out
of mischief, on a shared LAN. It does not protect the traffic.

- **Replay.** The handshake is safe against replay. The nonce is fresh
  for every connection, so a recorded `hello` is useless later. The
  password itself never crosses the wire.
- **Offline guessing.** Anyone who can capture a handshake on the LAN
  (the nonce plus the MAC) can try passwords against it offline, as fast
  as their hardware allows. A short or dictionary password falls quickly.
  Use a long random one.
- **After the handshake** nothing is authenticated or encrypted. Anyone
  on the path can read the log, the chat and the spots, and could inject
  or alter messages on an established connection.
- **Admin page.** The web admin page has no login. Keep it on
  `127.0.0.1` unless the LAN is trusted.

This is meant for a closed contest LAN. Do not expose TCP 9888, UDP 9888
or the admin port to the internet. To reach a server from outside, use a
VPN (WireGuard, Tailscale, …) and connect by address. Discovery
broadcasts don't cross it, so enter the server's address in **Connect
to server…**.
