package app

import (
	"os"
	"strings"
	"testing"
)

func TestParseCommand(t *testing.T) {
	for _, c := range []struct {
		in     string
		action CommandAction
		arg    string
	}{
		{"op", CmdOperator, ""},
		{"DELETEALL", CmdDeleteAll, ""},
		{"exit", CmdQuit, ""},
		{"usb", CmdMode, "SSB"},
		{"psk63", CmdMode, "PSK63"},
		{"swap", CmdUnknown, ""},
	} {
		got, ok := ParseCommand(c.in)
		if !ok || got.Action != c.action || got.Arg != c.arg {
			t.Errorf("%s: %+v %v, want action %d arg %q", c.in, got, ok, c.action, c.arg)
		}
	}
	for _, call := range []string{"SM7IUN", "K1ABC", "ES2MU", "3525", "DL", "K", "W1AW/P", "RUN1"} {
		if _, ok := ParseCommand(call); ok {
			t.Errorf("%s parsed as a command", call)
		}
	}
	if m := RadioMode(Command{Radio: "SSB"}, "80"); m != "LSB" {
		t.Errorf("SSB on 80 m: %s", m)
	}
	if m := RadioMode(Command{Radio: "SSB"}, "20"); m != "USB" {
		t.Errorf("SSB on 20 m: %s", m)
	}
}

// TestCommandsDocumented checks that docs/COMMANDS.md has a row for every
// command word and mode word.
func TestCommandsDocumented(t *testing.T) {
	b, err := os.ReadFile("../../docs/COMMANDS.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for _, c := range Commands {
		for _, n := range c.Names {
			if !strings.Contains(doc, "`"+n+"`") {
				t.Errorf("docs/COMMANDS.md does not list %s", n)
			}
		}
	}
	for w := range ModeWords {
		if !strings.Contains(doc, "`"+w+"`") {
			t.Errorf("docs/COMMANDS.md does not list mode word %s", w)
		}
	}
}

func TestSuggestCommand(t *testing.T) {
	for in, want := range map[string]string{
		"OPON":     "OP",     // other loggers' word
		"opoff":    "OPOUT",  // case
		"REPAT":    "REPEAT", // a letter left out
		"REPEATT":  "REPEAT", // one too many
		"RSECORE":  "RESCORE",
		"SETINGS":  "SETTINGS",
		"SELFSOPT": "SELFSPOT", // two swapped
		"EXPROT":   "EXPORT",
		"RTYY":     "RTTY", // mode word
		"MESS":     "MESSAGES",
		"SYNCALLL": "SYNCALL",
		"SWAP":     "", // nothing close
		"XYZZY":    "",
	} {
		if got := SuggestCommand(in); got != want {
			t.Errorf("SuggestCommand(%s) = %q, want %q", in, got, want)
		}
	}
	if c, _ := ParseCommand("repat"); c.Suggest != "REPEAT" {
		t.Errorf("ParseCommand(repat): %+v", c)
	}
	if got := UnknownCommandText(Command{Name: "OPON", Suggest: "OP"}); got != "OPON is not a command. Did you mean OP?" {
		t.Errorf("UnknownCommandText: %s", got)
	}
}

// TestOtherLoggerWords checks that every other logger's word suggests a
// real command and is no OpenLog word itself.
func TestOtherLoggerWords(t *testing.T) {
	for w, s := range OtherLoggerWords {
		if c, ok := ParseCommand(w); !ok || c.Action != CmdUnknown {
			t.Errorf("%s is an OpenLog word or a callsign (%+v %v)", w, c, ok)
		}
		if c, ok := ParseCommand(s); !ok || c.Action == CmdUnknown {
			t.Errorf("%s suggests %s, which is no command", w, s)
		}
	}
}
