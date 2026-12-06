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

// keyHelp lists the keys for Help → Keyboard and commands.
func keyHelp() string {
	var b strings.Builder
	line := func(k, what string) { b.WriteString(padRight(k, 22) + what + "\n") }
	b.WriteString("Entry line\n")
	line("F1–F7", "send message (Cmd+1…7 on a Mac)")
	line("Shift+F1–F7", "edit that message")
	line("Ins  ;", "send call + exchange")
	line("+  =", "send TU and log")
	line("Enter", "Enter Sends Message (ESM)")
	line("Ctrl+Enter", "log without sending")
	line("Space", "fill RST, next field")
	line("Esc", "stop transmitting / repeat loop")
	line("Ctrl+W  Alt+W  F11", "initialize QSO (wipe)")
	line("Ctrl+Z", "restore the wiped QSO")
	line("Ctrl+A", "add the call to the band map")
	line("Up / Down", "move through the log and edit a QSO")
	line("  Enter / Esc", "  save / cancel the edit")
	line("PgUp / PgDn", "scroll the log one page")
	line("Ctrl+PgUp / PgDn", "scroll the log 5 pages")
	line("Ctrl+Home / End", "first / last QSO")
	line("3525 + Enter", "QSY to 3525 kHz")
	line("HELP, OP, CW…", "commands typed in the call field (below)")
	b.WriteString("\nCommands and windows (menus show the full list)\n")
	line("Alt+F1 / Alt+F2", "next lower / higher band")
	line("Ctrl+F1 / Ctrl+F2", "previous / next mode")
	line("Alt+F3  Ctrl+S", "spot / self-spot")
	line("Alt+F9 / Alt+F10", "CW speed down / up (Alt+V set)")
	line("Alt+F  Ctrl+X", "edit last QSO / toggle X-QSO")
	line("Ctrl+G  Ctrl+Q", "go to QSO number / last QSO")
	line("Ctrl+O", "operator login")
	line("Ctrl+M  Ctrl+R", "ESM on/off / repeat CQ loop")
	line("Ctrl+F12  Alt+F12", "turn antenna short / long path")
	line("Alt+G  Alt+T", "message to chat / cluster command")
	line("Alt+S Alt+R Alt+Z", "summary / rate / multipliers")
	line("Alt+O Alt+J Alt+I", "cluster / network / network chat")
	b.WriteString("\nOn a Mac: Ctrl is the Control key and Alt the Option key.\n")
	b.WriteString("F-keys need fn unless \"Use F1, F2, etc. keys as standard\n")
	b.WriteString("function keys\" is on (System Settings → Keyboard); F11 may\n")
	b.WriteString("show the desktop, so use Ctrl+W. Cmd+N/O new/open log,\n")
	b.WriteString("Cmd+, settings, Cmd+Q quit.\n")
	b.WriteString("\nCommands: type in the call field, then Enter\n")
	for _, c := range app.Commands {
		line(strings.Join(c.Names, ", "), c.Help)
	}
	line("CW, SSB, FT8…", "change the mode")
	b.WriteString("\nMessage placeholders\n")
	for _, p := range macro.Placeholders {
		line("{"+p.Name+"}", p.Help)
	}
	line("{zone}, {dok}…", "what was received in that exchange field")
	return b.String()
}

func padRight(s string, n int) string {
	if r := len([]rune(s)); r < n {
		return s + strings.Repeat(" ", n-r)
	}
	return s + " "
}
