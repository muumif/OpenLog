package desktop

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/macro"
)

// Key bindings. Every command with a shortcut is a keyAction in one
// table, keyActions: the menus, the entry line, Help → Keyboard and
// commands and Settings → Keyboard follow it. The operator's changes are
// config.Settings.Keys; an action not in it has its default keys. Plain
// keys (F1…F7, Ins, Enter, Space, Esc, F11…) are the entry line's own and
// fixed (entryLine.key, entryLine.rune). On a Mac, Ctrl is the Control
// key and Alt the Option key, as on a PC keyboard; Mac keyboards also get
// Cmd+1…7 for F1…F7 (the top row is media keys unless fn is held) and ;
// for Ins.

// keyAction is a command the operator can bind keys to.
type keyAction struct {
	id    string   // its name in settings.json "keys": never rename one
	menu  string   // the menu it is in, or menuEntry; groups it in Settings → Keyboard
	label string   // as Settings → Keyboard and the help show it
	keys  []string // default keys, as keyText writes them
	mac   []string // the default on macOS when it differs from keys
	// entry: the keys work in the entry line and when nothing has the
	// keyboard, not in other fields (chat, search); the others are menu
	// shortcuts and work wherever the keyboard is.
	entry bool
	also  string         // fixed keys doing the same, shown with the others (F11)
	run   func(*logView) // the action of one that is no menu item
}

// menuEntry groups the entry-line actions that are in no menu.
const menuEntry = "Entry line"

// defaults are the action's default keys on this platform.
func (a keyAction) defaults() []string {
	if runtime.GOOS == "darwin" && a.mac != nil {
		return a.mac
	}
	return a.keys
}

func keys(k ...string) []string { return k }

var keyActions = []keyAction{
	{id: "log_only", menu: menuEntry, label: "Log without sending", keys: keys("Ctrl+Enter"), entry: true, run: (*logView).logOnly},
	{id: "add_to_bandmap", menu: menuEntry, label: "Add the call to the band map", keys: keys("Ctrl+A"), entry: true, run: (*logView).addToBandmap},
	{id: "scroll_up_5", menu: menuEntry, label: "Scroll the log up 5 pages", keys: keys("Ctrl+PgUp"), entry: true, run: func(v *logView) { v.log.scrollPages(-5) }},
	{id: "scroll_down_5", menu: menuEntry, label: "Scroll the log down 5 pages", keys: keys("Ctrl+PgDn"), entry: true, run: func(v *logView) { v.log.scrollPages(5) }},
	{id: "first_qso", menu: menuEntry, label: "First QSO", keys: keys("Ctrl+Home"), entry: true, run: func(v *logView) { v.log.list.ScrollToTop() }},
	{id: "last_qso", menu: menuEntry, label: "Last QSO", keys: keys("Ctrl+End"), entry: true, run: func(v *logView) { v.log.list.ScrollToBottom() }},

	{id: "new_log", menu: "Log", label: "New log", mac: keys("Cmd+N")},
	{id: "open_log", menu: "Log", label: "Open log", mac: keys("Cmd+O")},

	{id: "undo_clear", menu: "QSO", label: "Undo clear (restore the wiped QSO)", keys: keys("Ctrl+Z")},
	{id: "clear_entry", menu: "QSO", label: "Clear entry (wipe)", keys: keys("Ctrl+W", "Alt+W"), entry: true, also: "F11"},
	{id: "edit_last_qso", menu: "QSO", label: "Edit last QSO", keys: keys("Alt+F")},
	{id: "xqso", menu: "QSO", label: "Exclude from score (X-QSO)", keys: keys("Ctrl+X")},
	{id: "note_qso", menu: "QSO", label: "Note on QSO", keys: keys("Alt+N")},
	{id: "jump_to_qso", menu: "QSO", label: "Jump to QSO", keys: keys("Ctrl+G")},
	{id: "jump_to_newest", menu: "QSO", label: "Jump to newest QSO", keys: keys("Ctrl+Q")},

	{id: "running", menu: "Radio", label: "Running (CQ) or S&P", keys: keys("Ctrl+Tab")},
	{id: "band_down", menu: "Radio", label: "Band down", keys: keys("Alt+F1")},
	{id: "band_up", menu: "Radio", label: "Band up", keys: keys("Alt+F2")},
	{id: "mode_previous", menu: "Radio", label: "Previous mode", keys: keys("Ctrl+F1")},
	{id: "mode_next", menu: "Radio", label: "Next mode", keys: keys("Ctrl+F2")},
	{id: "antenna", menu: "Radio", label: "Point antenna at station", keys: keys("Ctrl+F12")},
	{id: "antenna_long_path", menu: "Radio", label: "Point antenna, long path", keys: keys("Alt+F12")},
	{id: "rotator_stop", menu: "Radio", label: "Stop rotator", keys: keys("Ctrl+Shift+F12")},
	{id: "reconnect", menu: "Radio", label: "Reconnect hardware", keys: keys("Ctrl+Alt+R")},
	// Two entry lines (SO2V, SO2R); with one they do nothing.
	{id: "line_1", menu: "Radio", label: "Entry line 1", keys: keys("Ctrl+Left"), entry: true, run: func(v *logView) { v.focusLine(1) }},
	{id: "line_2", menu: "Radio", label: "Entry line 2", keys: keys("Ctrl+Right"), entry: true, run: func(v *logView) { v.focusLine(2) }},
	{id: "line_other", menu: "Radio", label: "Other entry line", entry: true, also: "\\", run: (*logView).swapLine},
	{id: "tx_other", menu: "Radio", label: "Transmit on the other radio", keys: keys("Ctrl+\\"), entry: true, run: (*logView).swapTX},
	{id: "stereo", menu: "Radio", label: "Hear both radios (stereo)", entry: true, also: "`", run: (*logView).toggleStereo},

	{id: "send_f1", menu: "Keyer", label: "Send F1", mac: keys("Cmd+1"), entry: true},
	{id: "send_f2", menu: "Keyer", label: "Send F2", mac: keys("Cmd+2"), entry: true},
	{id: "send_f3", menu: "Keyer", label: "Send F3", mac: keys("Cmd+3"), entry: true},
	{id: "send_f4", menu: "Keyer", label: "Send F4", mac: keys("Cmd+4"), entry: true},
	{id: "send_f5", menu: "Keyer", label: "Send F5", mac: keys("Cmd+5"), entry: true},
	{id: "send_f6", menu: "Keyer", label: "Send F6", mac: keys("Cmd+6"), entry: true},
	{id: "send_f7", menu: "Keyer", label: "Send F7", mac: keys("Cmd+7"), entry: true},
	{id: "esm", menu: "Keyer", label: "Enter sends messages (ESM) on or off", keys: keys("Ctrl+M")},
	{id: "repeat_cq", menu: "Keyer", label: "Auto-repeat CQ on or off", keys: keys("Ctrl+R")},
	{id: "dual_cq", menu: "Keyer", label: "Dual CQ on or off (two entry lines)", keys: keys("Ctrl+Shift+R")},
	{id: "cw_speed", menu: "Keyer", label: "Set CW speed", keys: keys("Alt+V")},
	// Alt+PgDn / Alt+PgUp too: Linux desktops such as GNOME take Alt+F10
	// (maximize) before the program sees it.
	{id: "cw_slower", menu: "Keyer", label: "CW slower", keys: keys("Alt+F9", "Alt+PgDn")},
	{id: "cw_faster", menu: "Keyer", label: "CW faster", keys: keys("Alt+F10", "Alt+PgUp")},
	{id: "edit_messages", menu: "Keyer", label: "Edit messages", keys: keys("Ctrl+Alt+C")},

	{id: "cluster_command", menu: "Spots", label: "Cluster command", keys: keys("Alt+T")},
	{id: "spot_station", menu: "Spots", label: "Spot this station", keys: keys("Alt+F3")},
	{id: "spot_myself", menu: "Spots", label: "Spot myself", keys: keys("Ctrl+S")},
	{id: "next_spot_up", menu: "Spots", label: "Next spot up (band map)", keys: keys("Ctrl+Up")},
	{id: "next_spot_down", menu: "Spots", label: "Next spot down (band map)", keys: keys("Ctrl+Down")},

	{id: "change_operator", menu: "Team", label: "Change operator", keys: keys("Ctrl+O")},
	{id: "chat_message", menu: "Team", label: "Message to chat", keys: keys("Alt+G")},

	{id: "view_" + winSummary, menu: "View", label: "Summary", keys: keys("Alt+S")},
	{id: "view_" + winRate, menu: "View", label: "Rate", keys: keys("Alt+R")},
	{id: "view_" + winMults, menu: "View", label: "Multipliers", keys: keys("Alt+Z")},
	{id: "view_" + winPartials, menu: "View", label: "Check partials"},
	{id: "view_" + winNPlusOne, menu: "View", label: "Check N+1"},
	{id: "view_" + winCheckCall, menu: "View", label: "Check callsign"},
	{id: "view_" + winCheckMults, menu: "View", label: "Check multipliers"},
	{id: "view_" + winLookup, menu: "View", label: "Station info"},
	{id: "view_" + winBandmap, menu: "View", label: "Band map"},
	{id: "view_" + winBandmap2, menu: "View", label: "Band map 2"},
	{id: "view_" + winWorldMap, menu: "View", label: "World map"},
	{id: "view_" + winCluster, menu: "View", label: "Cluster", keys: keys("Alt+O")},
	{id: "view_" + winSolar, menu: "View", label: "Solar data"},
	{id: "view_" + winRecorder, menu: "View", label: "Recorder"},
	{id: "view_" + winNetwork, menu: "View", label: "Network", keys: keys("Alt+J")},
	{id: "network_chat", menu: "View", label: "Network chat", keys: keys("Alt+I")},

	{id: "all_settings", menu: "Settings", label: "All settings", mac: keys("Cmd+,")},
}

func init() {
	for i := 1; i <= 7; i++ {
		key := strconv.Itoa(i)
		keyActionByID("send_f" + key).run = func(v *logView) { v.send(key) }
	}
}

// keyActionIndex is each action's index in keyActions, by id.
var keyActionIndex = func() map[string]int {
	m := make(map[string]int, len(keyActions))
	for i, a := range keyActions {
		m[a.id] = i
	}
	return m
}()

// keyActionByID is the action named id, or nil.
func keyActionByID(id string) *keyAction {
	if i, ok := keyActionIndex[id]; ok {
		return &keyActions[i]
	}
	return nil
}

// keyWords are the keys written otherwise than Fyne names them, and the
// other words parseKey accepts for them.
var keyWords = []struct {
	key   fyne.KeyName
	words []string // the first is how keyText writes it
}{
	{fyne.KeyPageUp, []string{"PgUp", "PageUp", "Prior"}},
	{fyne.KeyPageDown, []string{"PgDn", "PageDown", "Next"}},
	{fyne.KeyReturn, []string{"Enter", "Return"}},
	{fyne.KeyEscape, []string{"Esc", "Escape"}},
	{fyne.KeyBackspace, []string{"Backspace"}},
	{fyne.KeyInsert, []string{"Ins", "Insert"}},
	{fyne.KeyDelete, []string{"Del", "Delete"}},
}

// plainKeys are the other keys a shortcut can have, as Fyne names them.
var plainKeys = func() map[string]fyne.KeyName {
	m := map[string]fyne.KeyName{}
	for _, k := range []fyne.KeyName{fyne.KeyTab, fyne.KeyUp, fyne.KeyDown, fyne.KeyLeft, fyne.KeyRight,
		fyne.KeyHome, fyne.KeyEnd, fyne.KeySpace, fyne.KeyApostrophe, fyne.KeyComma, fyne.KeyMinus,
		fyne.KeyPeriod, fyne.KeySlash, fyne.KeyBackslash, fyne.KeyLeftBracket, fyne.KeyRightBracket,
		fyne.KeySemicolon, fyne.KeyEqual, fyne.KeyAsterisk, fyne.KeyPlus, fyne.KeyBackTick} {
		m[strings.ToUpper(string(k))] = k
	}
	for c := 'A'; c <= 'Z'; c++ {
		m[string(c)] = fyne.KeyName(string(c))
	}
	for c := '0'; c <= '9'; c++ {
		m[string(c)] = fyne.KeyName(string(c))
	}
	for i := 1; i <= 12; i++ {
		m["F"+strconv.Itoa(i)] = fyne.KeyName("F" + strconv.Itoa(i))
	}
	return m
}()

// superWord is what the Super modifier is called here.
func superWord() string {
	switch runtime.GOOS {
	case "darwin":
		return "Cmd"
	case "windows":
		return "Win"
	}
	return "Super"
}

// keyText writes a shortcut as settings.json and the dialogs show it:
// Ctrl+Alt+Shift+Cmd+key.
func keyText(cs *desktop.CustomShortcut) string {
	var b strings.Builder
	for _, m := range []struct {
		mod  fyne.KeyModifier
		word string
	}{{fyne.KeyModifierControl, "Ctrl"}, {fyne.KeyModifierAlt, "Alt"}, {fyne.KeyModifierShift, "Shift"}, {fyne.KeyModifierSuper, superWord()}} {
		if cs.Modifier&m.mod != 0 {
			b.WriteString(m.word + "+")
		}
	}
	key := normalKey(cs.KeyName)
	for _, w := range keyWords {
		if w.key == key {
			return b.String() + w.words[0]
		}
	}
	return b.String() + string(key)
}

// parseKey reads a shortcut written as keyText writes it; case, the
// order of the modifiers and other names for them (Control, Option, Cmd,
// Super, Win) do not matter.
func parseKey(s string) (*desktop.CustomShortcut, error) {
	text := strings.TrimSpace(s)
	parts := strings.Split(text, "+")
	if strings.HasSuffix(text, "++") { // the plus key
		parts = append(parts[:len(parts)-2], "+")
	}
	cs := &desktop.CustomShortcut{}
	for i, p := range parts {
		word := strings.ToUpper(strings.TrimSpace(p))
		if i < len(parts)-1 {
			switch word {
			case "CTRL", "CONTROL":
				cs.Modifier |= fyne.KeyModifierControl
			case "ALT", "OPTION", "OPT":
				cs.Modifier |= fyne.KeyModifierAlt
			case "SHIFT":
				cs.Modifier |= fyne.KeyModifierShift
			case "CMD", "COMMAND", "SUPER", "WIN", "META":
				cs.Modifier |= fyne.KeyModifierSuper
			default:
				return nil, fmt.Errorf("%q: %q is not Ctrl, Alt, Shift or %s", s, p, superWord())
			}
			continue
		}
		for _, w := range keyWords {
			for _, alias := range w.words {
				if strings.EqualFold(alias, word) {
					cs.KeyName = w.key
				}
			}
		}
		if cs.KeyName == "" {
			cs.KeyName = plainKeys[word]
		}
		if cs.KeyName == "" {
			return nil, fmt.Errorf("%q: no key %q", s, p)
		}
	}
	return cs, nil
}

// normalKey is the key a shortcut is bound to: the keypad's Enter is
// Enter.
func normalKey(k fyne.KeyName) fyne.KeyName {
	if k == fyne.KeyEnter {
		return fyne.KeyReturn
	}
	return k
}

// checkKey says why a shortcut cannot be bound: it needs Ctrl, Alt or
// Cmd (Shift and a plain key type into the fields), and copy and paste
// keep their keys, as does Cmd+Q (quit) on a Mac.
func checkKey(cs *desktop.CustomShortcut) error {
	text := keyText(cs)
	if cs.Modifier&(fyne.KeyModifierControl|fyne.KeyModifierAlt|fyne.KeyModifierSuper) == 0 {
		return fmt.Errorf("%s: a shortcut needs Ctrl, Alt or %s", text, superWord())
	}
	mod := editModifier()
	reserved := map[fyne.KeyName]string{fyne.KeyC: "copy", fyne.KeyV: "paste", fyne.KeyInsert: "copy"}
	if runtime.GOOS == "darwin" {
		reserved[fyne.KeyQ] = "quit"
	}
	if what := reserved[cs.KeyName]; what != "" && cs.Modifier == mod {
		return fmt.Errorf("%s is %s and stays so", text, what)
	}
	return nil
}

// editModifier is the modifier of the editing shortcuts (copy, paste,
// undo): Cmd on a Mac, Ctrl elsewhere.
func editModifier() fyne.KeyModifier {
	if runtime.GOOS == "darwin" {
		return fyne.KeyModifierSuper
	}
	return fyne.KeyModifierControl
}

// customOf is a shortcut as the key pressed: Fyne reports Ctrl+Z, Ctrl+A,
// Ctrl+X, Ctrl+C, Ctrl+V and Ctrl+Y (Cmd on a Mac), Shift+Insert and
// Shift+Delete as the standard editing shortcuts instead.
func customOf(s fyne.Shortcut) (*desktop.CustomShortcut, bool) {
	if cs, ok := s.(*desktop.CustomShortcut); ok {
		return cs, true
	}
	mod := editModifier()
	key := func(k fyne.KeyName, m fyne.KeyModifier) (*desktop.CustomShortcut, bool) {
		return &desktop.CustomShortcut{KeyName: k, Modifier: m}, true
	}
	switch s := s.(type) {
	case *fyne.ShortcutUndo:
		return key(fyne.KeyZ, mod)
	case *fyne.ShortcutRedo:
		return key(fyne.KeyY, mod)
	case *fyne.ShortcutSelectAll:
		return key(fyne.KeyA, mod)
	case *fyne.ShortcutCut:
		if s.Secondary {
			return key(fyne.KeyDelete, fyne.KeyModifierShift)
		}
		return key(fyne.KeyX, mod)
	case *fyne.ShortcutCopy:
		if s.Secondary {
			return key(fyne.KeyInsert, mod)
		}
		return key(fyne.KeyC, mod)
	case *fyne.ShortcutPaste:
		if s.Secondary {
			return key(fyne.KeyInsert, fyne.KeyModifierShift)
		}
		return key(fyne.KeyV, mod)
	}
	return nil, false
}

// actionKeys are the keys of action a in the settings' keys: the
// operator's, else the defaults.
func actionKeys(set map[string][]string, a keyAction) []string {
	if k, ok := set[a.id]; ok {
		return k
	}
	return a.defaults()
}

// keyMap is the shortcuts bound to each action. The zero keyMap binds
// nothing.
type keyMap struct {
	byID  map[string][]*desktop.CustomShortcut // by action id
	byKey map[string]string                    // the action id, by keyText
}

// keyBindings reads the settings' keys. A key that cannot be bound, or
// that an earlier action already has, is left out.
func keyBindings(set map[string][]string) keyMap {
	m := keyMap{byID: map[string][]*desktop.CustomShortcut{}, byKey: map[string]string{}}
	for _, a := range keyActions {
		for _, k := range actionKeys(set, a) {
			cs, err := parseKey(k)
			if err != nil || checkKey(cs) != nil {
				continue
			}
			text := keyText(cs)
			if _, taken := m.byKey[text]; taken {
				continue
			}
			m.byKey[text] = a.id
			m.byID[a.id] = append(m.byID[a.id], cs)
		}
	}
	return m
}

// action is the id of the action bound to cs, or "".
func (m keyMap) action(cs *desktop.CustomShortcut) string { return m.byKey[keyText(cs)] }

// of are the shortcuts bound to action id.
func (m keyMap) of(id string) []*desktop.CustomShortcut { return m.byID[id] }

// texts are the keys of action id as keyText writes them.
func (m keyMap) texts(id string) []string {
	var out []string
	for _, k := range m.byID[id] {
		out = append(out, keyText(k))
	}
	return out
}

// keyIssue is one thing wrong with the keys set in Settings → Keyboard:
// a key bound to more than one action (reason ""), or a key an action
// cannot have.
type keyIssue struct {
	key    string   // as typed or as keyText writes it
	ids    []string // the actions concerned, in table order
	reason string   // why the key cannot be bound
}

// text is the issue as the list above the keys shows it.
func (i keyIssue) text() string {
	if i.reason != "" {
		return keyActionByID(i.ids[0]).label + ": " + i.reason
	}
	both := ""
	if len(i.ids) == 2 {
		both = "both "
	}
	return i.key + " is the key of " + both + joinAnd(keyLabels(i.ids))
}

// rowText is the issue under the box of action id.
func (i keyIssue) rowText(id string) string {
	if i.reason != "" {
		return i.reason
	}
	var others []string
	for _, o := range i.ids {
		if o != id {
			others = append(others, o)
		}
	}
	return i.key + " is also the key of " + joinAnd(keyLabels(others))
}

func keyLabels(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = keyActionByID(id).label
	}
	return out
}

// joinAnd joins "A", "B" and "C" as "A, B and C".
func joinAnd(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// keyIssues are all that is wrong with the keys in set, in table order:
// keys that cannot be bound, and keys bound to more than one action.
func keyIssues(set map[string][]string) []keyIssue {
	var out []keyIssue
	owners := map[string][]string{}
	var order []string // the keys, first bound first
	for _, a := range keyActions {
		for _, k := range actionKeys(set, a) {
			cs, err := parseKey(k)
			if err == nil {
				err = checkKey(cs)
			}
			if err != nil {
				out = append(out, keyIssue{key: k, ids: []string{a.id}, reason: err.Error()})
				continue
			}
			text := keyText(cs)
			if len(owners[text]) == 0 {
				order = append(order, text)
			}
			if !slices.Contains(owners[text], a.id) {
				owners[text] = append(owners[text], a.id)
			}
		}
	}
	for _, k := range order {
		if len(owners[k]) > 1 {
			out = append(out, keyIssue{key: k, ids: owners[k]})
		}
	}
	return out
}

// keysError is the keys' issues as the error of Save.
type keysError []keyIssue

func (e keysError) Error() string {
	lines := make([]string, len(e))
	for i, is := range e {
		lines[i] = is.text()
	}
	return "Settings → Keyboard: " + strings.Join(lines, "; ")
}

// checkKeySet says what is wrong with keys set in Settings → Keyboard,
// all of it: nil, or a keysError.
func checkKeySet(set map[string][]string) error {
	if issues := keyIssues(set); len(issues) > 0 {
		return keysError(issues)
	}
	return nil
}

// bindKeys reads the key settings for the menus about to be built.
func (u *UI) bindKeys() {
	u.keys = keyBindings(u.Manager.Settings().Keys)
	u.keyItems = map[string]*fyne.MenuItem{}
}

// bound is the menu item of action id. A menu shortcut is its first key
// and the others follow the label; an entry-line action's keys all
// follow the label, as they only work there.
func (u *UI) bound(id, label string, action func()) *fyne.MenuItem {
	a := keyActionByID(id)
	if a == nil {
		panic("desktop: no key action " + id)
	}
	it := fyne.NewMenuItem(label, action)
	keys := u.keys.texts(id)
	if !a.entry && len(keys) > 0 {
		it.Shortcut = u.keys.of(id)[0]
		keys = keys[1:]
	}
	if a.also != "" {
		keys = append(keys, a.also)
	}
	if len(keys) > 0 {
		it.Label += "  (" + strings.Join(keys, ", ") + ")"
	}
	u.keyItems[id] = it
	return it
}

// runChord performs the action bound to a shortcut typed in the entry
// line or with nothing focused, if there is one: a menu item's action (a
// menu shortcut whose key is not the first, or one Fyne reports as an
// editing shortcut), or the action's own.
func (v *logView) runChord(s *desktop.CustomShortcut) bool {
	id := v.u.keys.action(s)
	if id == "" {
		return false
	}
	if it := v.u.keyItems[id]; it != nil {
		if !it.Disabled && it.Action != nil {
			it.Action()
		}
		return true
	}
	if a := keyActionByID(id); a != nil && a.run != nil {
		a.run(v)
		return true
	}
	return false
}

// chordShortcuts are the shortcuts registered on the canvas for when
// nothing has the keyboard: every key bound, the keypad's Enter with
// Enter.
func (u *UI) chordShortcuts() []*desktop.CustomShortcut {
	var out []*desktop.CustomShortcut
	for _, a := range keyActions {
		for _, k := range u.keys.of(a.id) {
			out = append(out, k)
			if k.KeyName == fyne.KeyReturn {
				out = append(out, &desktop.CustomShortcut{KeyName: fyne.KeyEnter, Modifier: k.Modifier})
			}
		}
	}
	return out
}

// muteMenuShortcuts takes the shortcuts off the menu items until the
// function returned puts them back, so that the keys pressed in Settings
// → Keyboard reach the dialog instead of the menu.
func (u *UI) muteMenuShortcuts() func() {
	m := u.Window.MainMenu()
	if m == nil {
		return func() {}
	}
	saved := map[*fyne.MenuItem]fyne.Shortcut{}
	var walk func(items []*fyne.MenuItem)
	walk = func(items []*fyne.MenuItem) {
		for _, it := range items {
			if it.Shortcut != nil {
				saved[it] = it.Shortcut
				it.Shortcut = nil
			}
			if it.ChildMenu != nil {
				walk(it.ChildMenu.Items)
			}
		}
	}
	for _, menu := range m.Items {
		walk(menu.Items)
	}
	m.Refresh()
	return func() {
		for it, sc := range saved {
			it.Shortcut = sc
		}
		saved = nil
		if m := u.Window.MainMenu(); m != nil {
			m.Refresh()
		}
	}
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
// Ins on keyboards without an Insert key. With two entry lines \ gives
// the keyboard to the other line and ` hears both radios.
func (l *entryLine) rune(r rune) bool {
	switch {
	case r == ' ':
		l.nextField()
	case r == '+' || r == '=':
		l.v.tuAndLog()
	case r == ';':
		l.v.send("INS")
	case r == '\\' && len(l.v.lines) == 2:
		l.v.swapLine()
	case r == '`' && len(l.v.lines) == 2:
		l.v.toggleStereo()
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
// placeholders, as Help → Keyboard and commands lists them; the
// shortcuts as keys binds them.
func keyHelpSections(keys keyMap) []helpSection {
	entry := helpSection{title: "Entry line", rows: [][2]string{
		{"F1–F7", "send message"},
		{"Shift+F1–F7", "edit that message"},
		{"Ins  ;", "send call + exchange"},
		{"+  =", "send TU and log"},
		{"Enter", "Enter Sends Message (ESM)"},
		{"Space", "fill RST, next field"},
		{"Tab / Shift+Tab", "next / previous field, round the entry line"},
		{"Esc", "stop transmitting / repeat loop; close a dialog"},
		{"F11", "clear entry (wipe)"},
		{"Up / Down", "move through the log and edit a QSO"},
		{"  Enter / Esc", "  save / cancel the edit"},
		{"PgUp / PgDn", "scroll the log one page"},
		{"3525 + Enter", "QSY to 3525 kHz"},
		{"\\  `", "with two radios: other entry line / hear both"},
		{"HELP, OP, CW…", "commands typed in the call field (below)"},
	}}
	windows := helpSection{title: "Commands and windows (Settings → Keyboard changes the keys)"}
	for _, a := range keyActions {
		k := keys.texts(a.id)
		if len(k) == 0 {
			continue
		}
		row := [2]string{strings.Join(k, "  "), a.label}
		if a.entry {
			entry.rows = append(entry.rows, row)
		} else {
			windows.rows = append(windows.rows, row)
		}
	}
	mac := helpSection{title: "On a Mac", text: "Ctrl is the Control key and Alt the Option key.\n" +
		"Ctrl+Up / Ctrl+Down and Ctrl+Left / Ctrl+Right are Mission\n" +
		"Control's unless turned off in System Settings → Keyboard →\n" +
		"Keyboard Shortcuts, or moved in Settings → Keyboard.\n" +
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

// keyHelp is the text of Help → Keyboard and commands, the shortcuts as
// keys binds them. With a search,
// only the rows containing every word of it, under their section titles;
// a section whose title matches is shown whole. "" when nothing matches.
func keyHelp(keys keyMap, search string) string {
	words := strings.Fields(strings.ToLower(search))
	has := func(s string) bool { return hasWords(s, words) }
	var b strings.Builder
	for _, sec := range keyHelpSections(keys) {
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
