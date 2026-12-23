package app

import (
	"fmt"
	"strings"
)

// CommandAction is what a call-field command does: these words typed in
// the callsign field followed by Enter are commands; front ends carry out
// the actions.
type CommandAction int

// The call-field commands; Commands lists the words for each.
const (
	CmdNewLog CommandAction = iota + 1
	CmdOpenLog
	CmdCloseLog
	CmdReopenLog
	CmdReload
	CmdExport
	CmdImport
	CmdBackup
	CmdDeleteAll
	CmdRescore
	CmdQuit
	CmdOperator
	CmdOperatorOut
	CmdRun
	CmdSP
	CmdESM
	CmdRepeat
	CmdSelfSpot
	CmdOnline
	CmdOffline
	CmdSyncAll
	CmdSettings
	CmdNetwork
	CmdKeyer
	CmdMessages
	CmdReconnect
	CmdVersion
	CmdHelp
	CmdMode    // a mode word: Arg is the contest mode, Radio the radio mode
	CmdUnknown // a word that cannot be a callsign and is no command
)

// CommandInfo describes a call-field command for help and docs.
type CommandInfo struct {
	Names  []string // the word to type, then other accepted words
	Action CommandAction
	Help   string
}

// Commands are the call-field commands in the order help and
// docs/COMMANDS.md list them (TestCommandsDocumented keeps that file
// current).
var Commands = []CommandInfo{
	{[]string{"NEW"}, CmdNewLog, "create a new log"},
	{[]string{"OPEN"}, CmdOpenLog, "open a log"},
	{[]string{"CLOSE"}, CmdCloseLog, "close the log (asks first)"},
	{[]string{"REOPEN"}, CmdReopenLog, "close and open the log again"},
	{[]string{"RELOAD"}, CmdReload, "read the contest definitions and reference data again"},
	{[]string{"EXPORT"}, CmdExport, "export the log as Cabrillo"},
	{[]string{"IMPORT"}, CmdImport, "import QSOs (ADIF or Cabrillo)"},
	{[]string{"BACKUP"}, CmdBackup, "save a copy of the log in the backup folder"},
	{[]string{"DELETEALL"}, CmdDeleteAll, "delete every QSO (asks first)"},
	{[]string{"RESCORE"}, CmdRescore, "score the whole log again"},
	{[]string{"QUIT", "EXIT"}, CmdQuit, "quit OpenLog (asks first)"},
	{[]string{"OP"}, CmdOperator, "change the operator"},
	{[]string{"OPOUT"}, CmdOperatorOut, "log the operator out"},
	{[]string{"RUN"}, CmdRun, "running: calling CQ"},
	{[]string{"SP"}, CmdSP, "search and pounce"},
	{[]string{"ESM"}, CmdESM, "turn Enter sends messages on or off"},
	{[]string{"REPEAT"}, CmdRepeat, "turn the repeating CQ on or off"},
	{[]string{"SELFSPOT"}, CmdSelfSpot, "spot myself on the cluster"},
	{[]string{"ONLINE"}, CmdOnline, "connect to the network server again (or choose one)"},
	{[]string{"OFFLINE"}, CmdOffline, "disconnect from the network server; QSOs are kept and sent later"},
	{[]string{"SYNCALL"}, CmdSyncAll, "compare the whole log with the network server's"},
	{[]string{"SETTINGS"}, CmdSettings, "open the settings"},
	{[]string{"NETWORK"}, CmdNetwork, "connect to a network server"},
	{[]string{"KEYER"}, CmdKeyer, "open the keyer settings"},
	{[]string{"MESSAGES"}, CmdMessages, "edit the function key messages"},
	{[]string{"RECONNECT"}, CmdReconnect, "reconnect radios, keyer and other hardware"},
	{[]string{"VERSION"}, CmdVersion, "show the version"},
	{[]string{"HELP"}, CmdHelp, "show keys and commands"},
}

// Command is a recognised call-field command.
type Command struct {
	Name   string // as typed, upper case
	Action CommandAction
	Arg    string // CmdMode: the contest mode
	Radio  string // CmdMode: the radio mode (USB, LSB, CW…)
	// Suggest is, for CmdUnknown, the command the operator probably
	// meant ("" when none is close): see SuggestCommand.
	Suggest string
}

var commandActions = func() map[string]CommandAction {
	m := map[string]CommandAction{}
	for _, c := range Commands {
		for _, n := range c.Names {
			m[n] = c.Action
		}
	}
	return m
}()

// ModeWords are the mode names that, typed in the call field, change the
// mode; each selects a contest mode.
var ModeWords = map[string]string{
	"CW": "CW", "SSB": "SSB", "USB": "SSB", "LSB": "SSB", "AM": "AM", "FM": "FM", "RTTY": "RTTY",
	"PSK31": "PSK31", "PSK63": "PSK63", "PSK125": "PSK125",
	"FT8": "FT8", "FT4": "FT4", "Q65": "Q65", "JS8": "JS8", "JT65": "JT65", "MSK144": "MSK144",
}

// ParseCommand recognises a call-field command. Callsigns always hold a
// digit, so any other word of three or more letters is CmdUnknown: it is
// neither sent nor logged.
func ParseCommand(text string) (Command, bool) {
	name := strings.ToUpper(strings.TrimSpace(text))
	if a, ok := commandActions[name]; ok {
		return Command{Name: name, Action: a}, true
	}
	if mode, ok := ModeWords[name]; ok {
		return Command{Name: name, Action: CmdMode, Arg: mode, Radio: name}, true
	}
	if len(name) >= 3 && strings.IndexFunc(name, func(r rune) bool { return r < 'A' || r > 'Z' }) < 0 {
		return Command{Name: name, Action: CmdUnknown, Suggest: SuggestCommand(name)}, true
	}
	return Command{}, false
}

// UnknownCommandText is the status line for a CmdUnknown word, with the
// command the operator probably meant.
func UnknownCommandText(c Command) string {
	if c.Suggest != "" {
		return fmt.Sprintf("%s is not a command. Did you mean %s?", c.Name, c.Suggest)
	}
	return c.Name + " is not a command (HELP lists them)"
}

// SelectMode checks that a mode command's mode is one of the contest's,
// with an error message otherwise.
func (s *Session) SelectMode(c Command) error {
	for _, m := range s.Def.Modes() {
		if m == c.Arg {
			return nil
		}
	}
	return fmt.Errorf("%s is not used in this contest (modes: %s)", c.Name, strings.Join(s.Def.Modes(), ", "))
}

// RadioMode is the radio mode for a contest mode on a band: SSB is LSB
// below 10 MHz (160, 80, 40 m) and USB above.
func RadioMode(c Command, band string) string {
	if c.Radio != "SSB" {
		return c.Radio
	}
	switch band {
	case "160", "80", "60", "40":
		return "LSB"
	}
	return "USB"
}
