package app

import "strings"

// OtherLoggerWords are command words of other contest loggers (DXLog.net,
// N1MM Logger+, Win-Test) and other likely words, each with the OpenLog
// command that does the same. Typed in the call field they are not
// commands, but SuggestCommand offers the OpenLog one.
var OtherLoggerWords = map[string]string{
	"OPON": "OP", "OPERATOR": "OP", "OPCHANGE": "OP", "LOGIN": "OP",
	"OPOFF": "OPOUT", "LOGOUT": "OPOUT", "LOGOFF": "OPOUT",
	"RUNNING": "RUN", "CQMODE": "RUN",
	"SNP": "SP", "SAP": "SP", "SANDP": "SP", "SEARCH": "SP", "POUNCE": "SP",
	"AUTOCQ": "REPEAT", "REPEATCQ": "REPEAT", "LOOP": "REPEAT", "RPT": "REPEAT",
	"SPOT": "SELFSPOT", "SPOTME": "SELFSPOT", "SELF": "SELFSPOT",
	"SETUP": "SETTINGS", "CONFIG": "SETTINGS", "CONFIGURE": "SETTINGS", "OPTIONS": "SETTINGS", "PREFS": "SETTINGS",
	"CONNECT": "ONLINE", "DISCONNECT": "OFFLINE",
	"SYNC": "SYNCALL", "RESYNC": "SYNCALL",
	"NET": "NETWORK", "SERVER": "NETWORK", "MULTI": "NETWORK",
	"MACROS": "MESSAGES", "MACRO": "MESSAGES", "MSG": "MESSAGES", "CWMSG": "MESSAGES",
	"WINKEYER": "KEYER", "WINKEY": "KEYER",
	"RESET": "RECONNECT", "RECONN": "RECONNECT", "PORTS": "RECONNECT",
	"VER": "VERSION", "ABOUT": "VERSION",
	"CABRILLO": "EXPORT", "CBR": "EXPORT", "ADIF": "EXPORT",
	"SAVE":  "BACKUP",
	"SCORE": "RESCORE", "RECALC": "RESCORE", "RECALCULATE": "RESCORE",
	"BYE": "QUIT", "END": "QUIT",
	"WIPEALL": "DELETEALL", "CLEARLOG": "DELETEALL",
	"REFRESH": "RELOAD",
	"PHONE":   "SSB", "DIGI": "RTTY",
}

// SuggestCommand is the command or mode word the operator probably meant
// by an unknown word: the OpenLog equivalent of another logger's command,
// a word one typo away (two for words of five letters or more), or the
// only command the word begins. It is "" when nothing is close or two
// words are equally close.
func SuggestCommand(word string) string {
	word = strings.ToUpper(strings.TrimSpace(word))
	if s, ok := OtherLoggerWords[word]; ok {
		return s
	}
	var words []string
	for _, c := range Commands {
		words = append(words, c.Names...)
	}
	for w := range ModeWords {
		words = append(words, w)
	}
	limit := 1
	if len(word) >= 5 {
		limit = 2
	}
	best, bestDist, tie := "", limit+1, false
	for _, w := range words {
		d := editDistance(word, w)
		switch {
		case d < bestDist:
			best, bestDist, tie = w, d, false
		case d == bestDist && w != best:
			tie = true
		}
	}
	if best != "" && !tie {
		return best
	}
	if best != "" {
		return ""
	}
	prefix := ""
	if len(word) >= 3 {
		for _, w := range words {
			if strings.HasPrefix(w, word) {
				if prefix != "" {
					return ""
				}
				prefix = w
			}
		}
	}
	return prefix
}

// editDistance counts the letters inserted, deleted, changed or swapped
// with a neighbour to turn a into b (optimal string alignment distance).
func editDistance(a, b string) int {
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}
