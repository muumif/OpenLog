package desktop

import (
	"runtime"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/macro"
)

// Key bindings of the entry line: keys handled by the entry field, by the
// main window and the menu shortcuts (see menu.go). On a Mac, Ctrl is the
// Control key and Alt the Option key, as on a PC keyboard; Mac keyboards
// also get Cmd+1…7 for F1…F7 (the top row is media keys unless fn is
// held) and ; for Ins.

// chord is an entry-line key combination and what it does.
type chord struct {
	key  fyne.KeyName
	mod  fyne.KeyModifier
	mac  bool // macOS only
	help string
	run  func(*logView)
}

var entryChords = []chord{
	{fyne.KeyW, fyne.KeyModifierControl, false, "initialize QSO (wipe)", func(v *logView) { v.entry.initialize() }},
	{fyne.KeyW, fyne.KeyModifierAlt, false, "initialize QSO (wipe)", func(v *logView) { v.entry.initialize() }},
	{fyne.KeyReturn, fyne.KeyModifierControl, false, "log without sending", (*logView).logOnly},
	{fyne.KeyEnter, fyne.KeyModifierControl, false, "log without sending", (*logView).logOnly},
	{fyne.KeyA, fyne.KeyModifierControl, false, "add the call to the band map", (*logView).addToBandmap},
	{fyne.KeyZ, fyne.KeyModifierControl, false, "restore the wiped QSO", func(v *logView) { v.entry.restore() }},
	{fyne.KeyX, fyne.KeyModifierControl, false, "toggle X-QSO on the last QSO", (*logView).toggleXQSO},
	{fyne.KeyPageUp, fyne.KeyModifierControl, false, "scroll the log up 5 pages", func(v *logView) { v.log.scrollPages(-5) }},
	{fyne.KeyPageDown, fyne.KeyModifierControl, false, "scroll the log down 5 pages", func(v *logView) { v.log.scrollPages(5) }},
	// Alt+PgUp / Alt+PgDn change the CW speed too: Linux desktops such as
	// GNOME take Alt+F10 (maximize) before the program sees it.
	{fyne.KeyPageUp, fyne.KeyModifierAlt, false, "CW faster", func(v *logView) { v.speed(2) }},
	{fyne.KeyPageDown, fyne.KeyModifierAlt, false, "CW slower", func(v *logView) { v.speed(-2) }},
	{fyne.KeyHome, fyne.KeyModifierControl, false, "first QSO", func(v *logView) { v.log.list.ScrollToTop() }},
	{fyne.KeyEnd, fyne.KeyModifierControl, false, "last QSO", func(v *logView) { v.log.list.ScrollToBottom() }},
}

func init() {
	// Cmd+1…7 send F1…F7 on Mac keyboards.
	for i := 1; i <= 7; i++ {
		key := string(rune('0' + i))
		entryChords = append(entryChords, chord{fyne.KeyName(key), fyne.KeyModifierSuper, true, "message F" + key,
			func(v *logView) { v.send(key) }})
	}
}

// activeChords are the chords for this platform.
func activeChords() []chord {
	var out []chord
	for _, c := range entryChords {
		if !c.mac || runtime.GOOS == "darwin" {
			out = append(out, c)
		}
	}
	return out
}

// runChord performs a chord typed in the entry line, if it is one.
func (v *logView) runChord(s *desktop.CustomShortcut) bool {
	for _, c := range activeChords() {
		if c.key == s.KeyName && c.mod == s.Modifier {
			c.run(v)
			return true
		}
	}
	return false
}

// entryChord turns the standard shortcuts that Windows and Linux report
// for Ctrl+A, Ctrl+Z and Ctrl+X into their entry-line meanings (add to
// band map, restore QSO, X-QSO); copy and paste keep working. On a Mac
// these are Control chords and arrive as custom shortcuts anyway.
func entryChord(s fyne.Shortcut) (*desktop.CustomShortcut, bool) {
	if runtime.GOOS == "darwin" {
		return nil, false
	}
	key := map[string]fyne.KeyName{"SelectAll": fyne.KeyA, "Undo": fyne.KeyZ, "Cut": fyne.KeyX}[s.ShortcutName()]
	if key == "" {
		return nil, false
	}
	return &desktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierControl}, true
}

// heldModifiers reports the modifier keys held down now.
func heldModifiers() fyne.KeyModifier {
	if d, ok := fyne.CurrentApp().Driver().(desktop.Driver); ok {
		return d.CurrentKeyModifiers()
	}
	return 0
}

// key handles the plain entry keys; anything else is typed normally.
func (l *entryLine) key(name fyne.KeyName) bool {
	v := l.v
	switch name {
	case fyne.KeyF1, fyne.KeyF2, fyne.KeyF3, fyne.KeyF4, fyne.KeyF5, fyne.KeyF6, fyne.KeyF7:
		key := strings.TrimPrefix(string(name), "F")
		if heldModifiers()&fyne.KeyModifierShift != 0 {
			v.editMessage(key) // Shift+F1…F7 edits the message
		} else {
			v.send(key)
		}
	case fyne.KeyInsert:
		v.send("INS")
	case fyne.KeyTab:
		l.tab(heldModifiers()&fyne.KeyModifierShift != 0)
	case fyne.KeyReturn, fyne.KeyEnter:
		l.enterPressed()
	case fyne.KeyEscape:
		if l.editing != nil {
			l.endEdit()
		} else {
			v.abort()
		}
	case fyne.KeyF11:
		l.initialize()
	case fyne.KeyUp:
		v.moveCursor(-1) // into the log: edit the QSO above
	case fyne.KeyDown:
		v.moveCursor(1)
	case fyne.KeyPageUp:
		v.log.scrollPages(-1)
	case fyne.KeyPageDown:
		v.log.scrollPages(1)
	default:
		return false
	}
	return true
}

// rune handles the entry-line characters with a meaning: Space jumps to
// the next field, + and = (the plus key) send TU and log, and ; sends
// Ins on keyboards without an Insert key.
func (l *entryLine) rune(r rune) bool {
	switch r {
	case ' ':
		l.nextField()
	case '+', '=':
		l.v.tuAndLog()
	case ';':
		l.v.send("INS")
	default:
		return false
	}
	return true
}

// helpSection is one part of Help → Keyboard and commands: a title and
// either rows of key and meaning or a paragraph of text.
type helpSection struct {
	title string
	rows  [][2]string
	text  string
}

// keyHelpSections are the keys, call-field commands and message
// placeholders, as Help → Keyboard and commands lists them.
func keyHelpSections() []helpSection {
	entry := helpSection{title: "Entry line", rows: [][2]string{
		{"F1–F7", "send message (Cmd+1…7 on a Mac)"},
		{"Shift+F1–F7", "edit that message"},
		{"Ins  ;", "send call + exchange"},
		{"+  =", "send TU and log"},
		{"Enter", "Enter Sends Message (ESM)"},
		{"Ctrl+Enter", "log without sending"},
		{"Space", "fill RST, next field"},
		{"Tab / Shift+Tab", "next / previous field, round the entry line"},
		{"Esc", "stop transmitting / repeat loop; close a dialog"},
		{"Ctrl+W  Alt+W  F11", "initialize QSO (wipe)"},
		{"Ctrl+Z", "restore the wiped QSO"},
		{"Ctrl+A", "add the call to the band map"},
		{"Up / Down", "move through the log and edit a QSO"},
		{"  Enter / Esc", "  save / cancel the edit"},
		{"PgUp / PgDn", "scroll the log one page"},
		{"Ctrl+PgUp / PgDn", "scroll the log 5 pages"},
		{"Ctrl+Home / End", "first / last QSO"},
		{"3525 + Enter", "QSY to 3525 kHz"},
		{"HELP, OP, CW…", "commands typed in the call field (below)"},
	}}
	windows := helpSection{title: "Commands and windows (menus show the full list)", rows: [][2]string{
		{"Ctrl+Tab", "switch between running (CQ) and S&P"},
		{"Alt+F1 / Alt+F2", "next lower / higher band"},
		{"Ctrl+F1 / Ctrl+F2", "previous / next mode"},
		{"Alt+F3  Ctrl+S", "spot / self-spot"},
		{"Ctrl+Up / Ctrl+Down", "next spot to work above / below (band map)"},
		{"Alt+F9 / Alt+F10", "CW speed down / up (Alt+V set)"},
		{"Alt+PgDn / Alt+PgUp", "CW speed down / up (where the desktop takes Alt+F10)"},
		{"Alt+F  Ctrl+X", "edit last QSO / toggle X-QSO"},
		{"Alt+N", "note on the selected QSO (else the last)"},
		{"Ctrl+G  Ctrl+Q", "go to QSO number / last QSO"},
		{"Ctrl+O", "operator login"},
		{"Ctrl+M  Ctrl+R", "ESM on/off / repeat CQ loop"},
		{"Ctrl+F12  Alt+F12", "turn antenna short / long path"},
		{"Alt+G  Alt+T", "message to chat / cluster command"},
		{"Alt+S Alt+R Alt+Z", "summary / rate / multipliers"},
		{"Alt+O Alt+J Alt+I", "cluster / network / network chat"},
	}}
	mac := helpSection{title: "On a Mac", text: "Ctrl is the Control key and Alt the Option key.\n" +
		"Ctrl+Up / Ctrl+Down are Mission Control's unless turned off in\n" +
		"System Settings → Keyboard → Keyboard Shortcuts; Spots menu.\n" +
		"F-keys need fn unless \"Use F1, F2, etc. keys as standard\n" +
		"function keys\" is on (System Settings → Keyboard); F11 may\n" +
		"show the desktop, so use Ctrl+W. Cmd+N/O new/open log,\n" +
		"Cmd+, settings, Cmd+Q quit."}
	commands := helpSection{title: "Commands: type in the call field, then Enter"}
	for _, c := range app.Commands {
		commands.rows = append(commands.rows, [2]string{strings.Join(c.Names, ", "), c.Help})
	}
	commands.rows = append(commands.rows, [2]string{"CW, SSB, FT8…", "change the mode"})
	placeholders := helpSection{title: "Message placeholders"}
	for _, p := range macro.Placeholders {
		placeholders.rows = append(placeholders.rows, [2]string{"{" + p.Name + "}", p.Help})
	}
	placeholders.rows = append(placeholders.rows, [2]string{"{zone}, {dok}…", "what was received in that exchange field"})
	return []helpSection{entry, windows, mac, commands, placeholders}
}

// keyHelp is the text of Help → Keyboard and commands. With a search,
// only the rows containing every word of it, under their section titles;
// a section whose title matches is shown whole. "" when nothing matches.
func keyHelp(search string) string {
	words := strings.Fields(strings.ToLower(search))
	has := func(s string) bool { return hasWords(s, words) }
	var b strings.Builder
	for _, sec := range keyHelpSections() {
		whole := has(sec.title)
		var rows strings.Builder
		for _, r := range sec.rows {
			if whole || has(r[0]+" "+r[1]) {
				rows.WriteString(padRight(r[0], 22) + r[1] + "\n")
			}
		}
		if sec.text != "" && (whole || has(sec.text)) {
			rows.WriteString(sec.text + "\n")
		}
		if rows.Len() == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(sec.title + "\n" + rows.String())
	}
	return b.String()
}

func padRight(s string, n int) string {
	if r := len([]rune(s)); r < n {
		return s + strings.Repeat(" ", n-r)
	}
	return s + " "
}
