# OpenLog UI design

How OpenLog's screens look and behave, for anyone adding a widget, window
or dialog. The desktop application (Fyne, `internal/ui/desktop`) is the
main front end; the browser UI (`internal/ui/web/static`) follows it. When
something here and the code disagree, fix one of them.

## Principles

1. **Familiar first.** Window titles, menu captions, shortcuts, column
   order and the fixed colours below are what contest operators already
   know (see `CLAUDE.md`, "Stable layout"); keep them stable. Change the
   look only where something is unreadable on a dark screen.
2. **Keyboard first.** The operator types calls all contest long. A new
   widget never keeps the keyboard: after a click, menu choice or dialog,
   focus goes back to the call field (`v.entry.focusCall()`). Typing with
   nothing focused already lands there (`logView.captureKeys`).
3. **Dense but readable.** Small screens carry many windows. Use the
   theme's padding and no extra margins; put long content in a scroll
   inside the window, never make the window larger. The start screens
   (log chooser, server window) are the exception: their sections are
   `Panel`s, set apart (below).
4. **Present, don't decide.** Widgets only show data and call into
   `internal/app`. Logic shared by both UIs (formatting rules aside)
   belongs there, so the desktop and browser stay in step.
5. **Both front ends.** A visible change in one UI is mirrored in the
   other in the same change.

## Theme (desktop)

OpenLog always uses its dark theme, `openLogTheme` in
`internal/ui/desktop/theme.go`: Fyne's dark theme with slate backgrounds,
brighter text and visible input borders. **Take colours from the theme**
(`theme.Color(theme.ColorName…)`, widget `Importance`) instead of
writing RGB values, so a palette change reaches every widget.

| Role | Theme name | Value |
|---|---|---|
| Window background | `ColorNameBackground` | `#1B212B` |
| Menus, dialogs, overlays | `ColorNameMenuBackground`, `ColorNameOverlayBackground` | `#242C38` |
| Table headers | `ColorNameHeaderBackground` | `#222A36` |
| Text | `ColorNameForeground` | `#ECF0F6` |
| Secondary text, placeholders, disabled | `ColorNamePlaceHolder`, `ColorNameDisabled` | `#95A1B3` |
| Input fill / border | `ColorNameInputBackground` / `ColorNameInputBorder` | `#2A3341` / `#4B586C` |
| Buttons | `ColorNameButton` | `#2E3847` |
| Separators, grid lines | `ColorNameSeparator` | `#3A4555` |
| Accent: headers, focus, primary buttons, links | `ColorNamePrimary` | `#4DA8FF` (sky blue) |
| Text on the accent | `ColorNameForegroundOnPrimary` | `#0B1422` |
| New multiplier, "needed" | `ColorNameSuccess` | `#5CE07A` (green) |
| Status messages, warnings | `ColorNameWarning` | `#FFB84D` (amber) |
| Dupes, errors | `ColorNameError` | `#FF6B6B` (coral) |
| Active / inactive window frame | `ColorNameInnerWindowBorder` / `…Inactive` | `#2B5C96` / `#2E3746` |

Hover, pressed and selection are translucent sky blue
(`#5AB4FF` at 15 % and 25 %, `#3D8BFD` at 38 %).

### Importance

Use widget `Importance` for meaning, not for decoration:

| Importance | Use for | Examples |
|---|---|---|
| `HighImportance` | the one primary action of a dialog or panel; key status | Save, Create, Connect; Score; RUN/S&P button |
| `SuccessImportance` | something new to work | the Mult cell of the entry line |
| `WarningImportance` | transient status text | the entry line's status message |
| `DangerImportance` | destructive buttons, data errors | Delete QSO, missing data notice |
| `LowImportance` | toolbar buttons, empty-state hints | toolbar, "No spots yet…" |

At most one `HighImportance` button per dialog or panel.

### Fixed colours

Some windows use fixed colours because operators recognise them at a
glance. They are named variables next to their widget. Reuse them; do not add near
copies.

| Where | Colours | Defined in |
|---|---|---|
| Check partials / N+1 / call / multipliers | background steel blue `#4682B4`; calls not worked white, needed lime `#00FF00`, dupes dark red `#8B0000`; calls in the log bold | `panels.go` (`checkBackground`, `checkColors`) |
| Check grids | entry's band or period `#1F4E86`, DXCC information line `#5A92C0`, text white | `checkwin.go` |
| Entry line while the call is a dupe | whole row `#B71C1C`, text stays white | `entryline.go` (`dupeRowColor`) |
| Statistics charts | series colours, one fixed colour per band, "All bands" orange `#FF9F43` | `statistics.go` (`seriesColors`, `bandColors`) |
| Solar data | values bold in `ColorNameSuccess` / `Warning` / `Error` by level (good / fair / poor), unrated values foreground, labels and closed VHF conditions `ColorNameDisabled`; browser `--mult` / `--fair` / `--dupe` | `desktop/solar.go`, `solar/solar.go` |
| World map | ocean `#2E6294`, land `#769E54`, borders `#4A6336`; spotters radio 1 red, radio 2 yellow; home white, worked station magenta `#FF3CC8`, outlined; country prefixes `#F4F4E8` Go Bold 9–13 px in a 1 px black halo (alpha `A0`) | `worldmap/earth.go`, `worldmap/worldmap.go`, `worldmap/labels.go` |

OpenLog's own entry-line signal: the **call rating border** (1.5 px, the
theme's success / warning / error colour at 60 % opacity: call known to
the check partials list and QRZ.com / HamQTH, to one of them, to
neither; `ratingBorder` in `entryline.go`, `.known/.partly/.unknown` on
`#entryForm` in the browser). It sits on the entry row's rectangle, so
it combines with the dupe fill.

A new colour needs a reason in a comment and must read on `#1B212B`, with
text contrast of at least 4.5:1.

## Type

- **Font.** Fyne's default sans-serif at **15 pt** (`theme.SizeNameText`,
  one point above Fyne's default). Do not set other text sizes except
  `theme.CaptionTextSize()` for chart axis labels and similar fine print.
- **Monospace** for anything read in columns or compared character by
  character: callsigns, frequencies, the log, check windows, rate and
  summary tables, info lines and bars, key names (F1, Ins). Use
  `fyne.TextStyle{Monospace: true}`.
- **Bold** for callsigns in the entry line and calls already in the log,
  table headers, window and section headings, the score. Bold monospace
  is the "this is a call" style.
- No italics, no underlines except links.

### Text conventions

- Captions in sentence case: "Check partials", "World map", "Display
  spotters". A menu item that opens a dialog asking for more input ends
  with "…".
- Times are UTC: clock `15:04:05Z`, log `HH:MM`, sunrise/sunset `1504z`.
- Frequencies in kHz with one decimal (`14025.0`).
- Distances in km, rounded, digits grouped with a space (`6 548 km`;
  `thousands()` in `logview.go`). Bearings in whole degrees (`Az 301°`).
- Name the thing a choice changes: "Running (CQ)" and "S&P", not "Mode 1".
- Empty states say what is missing and how to fix it ("No spots yet.
  Connect to a DX cluster (Spots → Connect to cluster).").
- Errors in plain words with the next step (`u.showError`); short
  statuses through `v.entry.setStatus`, which shows them in amber.

## Layout

### Main window

Top to bottom: menu bar, toolbar, the window area, status strip. The
log block (recent QSOs and the entry line) is docked bottom left as the
fixed background (`v.logArea`); everything else is a movable inner
window above it.

### Menu bar

Grouped by what the operator is doing, in this order (`menu.go`). A new
item goes in the group it belongs to; items that open a dialog end with
"…"; toggles carry a check mark.

| Menu | Items (shortcut) |
|---|---|
| Log | New log… (Cmd+N on Mac), Open log… (Cmd+O), Close log · Import ▸, Export ▸ · Recent logs ▸ · Show settings folder |
| QSO | Undo clear (Ctrl+Z), Clear entry (Ctrl+W, Alt+W, F11) · Edit last QSO… (Alt+F), Exclude from score (X-QSO) (Ctrl+X) · Jump to QSO… (Ctrl+G), Jump to newest QSO (Ctrl+Q) · Rescore log, Delete all QSOs… · Lock log (read only) ✓ |
| Radio | Running (CQ) ✓ · Band down / up (Alt+F1 / Alt+F2), Previous / Next mode (Ctrl+F1 / Ctrl+F2) · Point antenna at station (Ctrl+F12), Point antenna, long path (Alt+F12), Stop rotator (Ctrl+Shift+F12) · Reconnect hardware (Ctrl+Alt+R) |
| Keyer | Send ▸ (F1…F7, Call and exchange (Ins), Thank and log (+)) · Enter sends messages (ESM) ✓ (Ctrl+M), Auto-repeat CQ ✓ (Ctrl+R) · CW speed ▸ Set… (Alt+V) / Slower (Alt+F9) / Faster (Alt+F10) · Edit messages… (Ctrl+Alt+C) |
| Spots | Connect to cluster, Choose cluster node…, Disconnect, Cluster command… (Alt+T) · Spot this station (Alt+F3), Spot myself (Ctrl+S) · Clear band map |
| Team | Change operator… (Ctrl+O), Message to chat… (Alt+G) · Look up callsign (QRZ / HamQTH) |
| View | Summary (Alt+S), Rate (Alt+R), Multipliers (Alt+Z), Statistics ▸ Activity by hour / Operators / Beam headings · Check partials, Check N+1, Check callsign, Check multipliers, Station info · Band map, World map, Cluster (Alt+O), Solar data · Network (Alt+J), Network chat (Alt+I) · Save window layout, Restore window layout, Reset window positions |
| Settings | Contest and station…, Log columns…, Backups… · Radios…, Keyer…, Voice keyer…, SO2R controller…, Antenna switching…, Rotator… · Network…, UDP broadcast…, Cluster…, Callsign lookup…, Live score… · All settings… (Cmd+, on Mac) |
| Help | Keyboard and commands · Contest details, Contest rules, Contest website · Check for updates, About OpenLog |

With no log open the bar is Log, Settings (All settings…) and Help.

### Log chooser

Every section is a `Panel` (`panel.go`), not a `widget.Card` (which
draws in the window's own background, so cards run together): a
sub-heading title, an optional muted subtitle, the content, on the menu
background with a 1 px separator-coloured outline and rounded corners,
`panelPad` (12) inside and `PanelGap` (8) around, so 16 between two
panels; the chooser adds `PanelGap` at the window's edges. The server
window uses the same panels. The browser start screen and the server
admin page do the same with 20 px gaps and roomier panel padding.

The New log panel is `NewLogCard` (`newlog.go`), shared with the server
window: only the contest search and list ("Pick a contest to start a
log"; general log first). A click on a contest, or Enter in the search
(the first one listed), opens the **New log: <contest>** dialog: callsign,
operators, grid square, the contest rows (sent exchange, category,
power, assisted, band; hidden for a general log), log file, then Cancel
and Create log (high importance; Enter in the callsign creates too). It
stays open on an error. An empty callsign is filled in with the last
log's (`Manager.LastCall`, setting `last_call`, not shown in Settings).
The list keeps no selection, so the same contest can be picked again.
The browser UI (`#newDlg`) and the server admin page do the same.

Top to bottom: a header (Settings…, Back to the open log), the
**Network servers** panel, then the Open and New log panels side by side.
The servers card (`network.go`, `serversCard`) lists one low-importance,
left-aligned button per server found: name, contest, stations, QSOs,
address, a computer icon (an account icon and "(password)" when the
server wants one). With none found it shows a muted hint. **Connect to
server…** sits on its right. The list grows with the servers, so after
changing it refresh the card and the chooser's content, not just the
list. Discovery runs only while the chooser is shown (started in
`showChooser`, stopped in `closeView`).

The **Contest calendar** card (`calendar.go`, `calendarCard`) sits under
Open a log, the two sharing the left column (a two-row grid). One row
per contest: a low-importance, left-aligned button "Sat 12 Dec 1200Z
  36 h   Title" (a contest on now: "On now until Sun 1559Z", high
importance) with a pencil icon when OpenLog has the contest (it opens
the new-log dialog for it) or a calendar icon (it opens the calendar's
page), and an info icon button on the right that opens the page. A muted
note stands in while it loads, on an error or with no contests; the
source is credited at the bottom. Only http(s) links from the feed are
opened. The browser chooser stacks the same list under Open a log
(`.stack`), with a "details" link per row.

### Inner windows

A new panel is an inner window registered in `newLogView`:

```go
v.wm.add(winWorldMap, "World map", 14, v.worldMap.content, rect{0.3, 0, side - 0.3, 0.3}, false)
```

- **Id**: a `win…` constant in `windows.go`, also used by the menu and
  toolbar.
- **Title**: a short caption in sentence case.
- **Layout id**: the next free number. It is stored in the log's
  `formlayout` table (`9000 + id`); never renumber or reuse one.
- **Default place**: fractions of the window area. Keep clear of the log
  block bottom left (`side = 0.62`, `top = 0.6`).
- **Open by default** only for windows every operator needs.
- Add it to the View menu (`menu.go`, next to related windows) and, if
  operators open it often, a toolbar button (`window(…)` helper in `logview.go`,
  which returns focus to the call field).
- Content fills the window. Give it a sensible `MinSize` (at least about
  160×80) and its own scroll. Refresh it only while open (check
  `v.wm.byID[id].win != nil`), and use `onOpen` to redraw when it opens.
- Options of a window go in a right-click context menu
  (`TappedSecondary` → `widget.ShowPopUpMenuAtPosition`), with check
  marks for the current choices, saved in `config.Settings`. Fyne
  delivers a right-click only to the deepest widget under the mouse that
  takes clicks, focus or mouse events of any kind; if that widget has no
  `TappedSecondary`, nothing happens (a wrapper around it never hears
  it). So the widgets the operator clicks must take it themselves: the
  band map's rows (`spotRow`) and its list (`spotList`, since a list
  takes focus). Test with `clickTarget` (`desktop_test.go`), which picks
  the target as the real driver does; the test driver does not. The
  browser UI shows the same choices in `#ctxMenu` on `contextmenu`.

### Dialogs

- Simple forms: `formDialog(window, title, confirm, items, size, ok)`,
  one label/entry per row, in a scroll.
- Tables of inputs: a `dialog.NewCustomConfirm` with a `VBox` of rows. A
  row is a fixed-width key column (`container.NewGridWrap`) and equal
  columns (`container.NewGridWithColumns`). Example: the function key
  messages, with the key, the **CQ (Run)** message on the left and the
  **S&P** message on the right. Anything that has a run and an S&P
  variant uses this order.
- Buttons: Cancel on the left, the confirm action on the right in
  `HighImportance`, with a verb ("Save", "Create", "Connect"). Destructive
  buttons use `DangerImportance`.
- Size dialogs for their content, not the screen: about 360–960 wide.
  Use `d.Resize`.

### Spacing

Use Fyne's padding (`theme.Padding()`), separators
(`widget.NewSeparator()`) between groups, and `fixedHeight` gaps only
where the log block needs exact rows. Do not add blank labels for space.

## Custom widgets and drawing

- Extend `widget.BaseWidget` with a small renderer (`azimuthRose`,
  `gridCell` and `mapView` are examples). Read theme colours in `Layout`
  or `Refresh`, not once at start-up.
- Canvas text inside custom widgets: `canvas.NewText` with the theme's
  foreground and the type rules above.
- Raster pictures (maps, charts that Fyne cannot draw): render in Go in
  `internal/…`, antialiased with `golang.org/x/image/vector`, at the view
  size times `Canvas().Scale()` so HiDPI screens stay sharp. Show the
  result with `canvas.Image` (stretch or contain).
- Heavy drawing runs off the UI thread through `u.runTask` and comes back
  with `fyne.Do`. Drop results overtaken by newer requests (see the
  `gen` counter in `worldmap.go`). Coalesce bursts (typing, resizing,
  scrolling) with `v.later(key, fn)`.
- Never start goroutines or timers directly; use `u.runLoop`,
  `u.runTask` or `u.runAfter` so tests stay single-threaded.
- **Motion.** Only a change of what a picture shows moves (the world map's
  zoom and fit): about 250 ms, eased out, progress by the clock so slow
  machines drop frames instead of slowing down (`moveTo` in
  `worldmap.go`). Content updates (new minute, new spots) replace in place.
  Text and markers are not scaled with the picture: a move leaves the
  labels out and draws the markers at their size; labels appear at the end.
  The browser does the same with CSS transforms and skips it under
  `prefers-reduced-motion`.

## Server programs

`openlog-server-desktop` (`internal/ui/serverdesktop`) uses the desktop
theme (`desktop.Theme()`) and the same text conventions. One window,
about 1100×760: a header with the server's name, a status line (log,
contest, QSOs, address, stations) and **Start server** / **Stop
server** in `HighImportance` on the right, then tabs: Log, Network,
Clusters, Stations, Chat. The Log tab has the master log card and the
logger's own new-log form side by side (`desktop.NewLogCard`, the same
contest search and list as the log chooser, preselecting MULTI-OP);
change that form in one place for both. Forms use `widget.Form`; lists that grow (the
cluster output, the chat) are monospace and scroll to the newest line.
The password is a masked `widget.NewPasswordEntry`, with a low-importance
note under the form saying what it does not protect.

The headless server's admin page (`internal/ui/serverweb/static`) has
the same tabs and wording, and the browser UI's contest picker (search
over an 8-row list, arrow keys move in it, the proposed file follows the
contest until one is typed) and follows the Browser UI rules below. The
page is never sent the password, only whether one is set; it sends a new
one only when the operator types one. When a
tab, field or button is added to one, add it to the other.

## Browser UI

The browser UI uses CSS variables in `static/style.css`, light and dark
following the system, and system-ui 14 px text. Map desktop roles to
them:

| Desktop | CSS |
|---|---|
| Primary / accent | `--accent`, `button.primary` |
| Success (new mult) | `--mult` |
| Error (dupe) | `--dupe`, `button.danger` |
| Secondary text | `--muted`, `.subtle` |
| Panel / background | `--panel` / `--bg`, `--border` |
| Monospace content | `ui-monospace, monospace` (tables, `.calls`, `.info`, bars) |

A desktop window becomes a `<section class="panel">` with an `<h2>` title
(small, upper case, muted). Use `.wide` or `.tall` only for panels that
need the room. Dialogs are `<dialog>` with a grid form; side-by-side
inputs use the same order as the desktop (key, CQ, S&P).

The browser palette is GitHub-like rather than OpenLog's slate. When
touching it, move it towards the desktop values above.

## Checklist for a new widget

- [ ] Caption, menu position and shortcut consistent with the existing menus.
- [ ] Colours from the theme or Importance; any fixed colour named, commented and listed here.
- [ ] Monospace for calls, numbers and anything in columns; 15 pt text.
- [ ] Focus returns to the call field after clicks and dialogs.
- [ ] Inner window registered with a new layout id, a default place clear of the log, a View menu item.
- [ ] Options in a context menu with check marks, saved in settings.
- [ ] No work while closed; heavy work off the UI thread; bursts coalesced.
- [ ] Mirrored in the browser UI.
- [ ] A test in `desktop_test.go`, with a screenshot (`OPENLOG_SCREENSHOTS=dir go test ./internal/ui/desktop/`) that you have looked at.
- [ ] `docs/FEATURES.md` updated.
