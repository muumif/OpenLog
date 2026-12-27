package server

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"

	"github.com/muumif/openlog/internal/network"
)

// ChatExt is the suffix of the chat file beside the master log.
const ChatExt = ".chat.jsonl"

// chatKeep is how much chat is kept in memory and given to a station
// when it joins.
const chatKeep = 200

// maxChatText is the most characters of a chat line; the rest is cut.
const maxChatText = 1000

// chatLog is the network chat: appended to a file beside the log, the
// latest lines kept in memory.
type chatLog struct {
	f     *os.File
	lines []network.ChatMsg
}

func openChat(path string) (*chatLog, error) {
	c := &chatLog{}
	torn := false // the last line was cut short by a crash
	if f, err := os.Open(path); err == nil {
		rd := bufio.NewReader(f)
		for {
			line, err := rd.ReadBytes('\n') // of any length
			var m network.ChatMsg
			if json.Unmarshal(line, &m) == nil {
				c.keep(m)
			}
			if err != nil {
				torn = len(line) > 0
				break
			}
		}
		f.Close()
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	c.f = f
	if torn {
		f.WriteString("\n") // so that the next line stands alone
	}
	return c, nil
}

func (c *chatLog) keep(m network.ChatMsg) {
	c.lines = append(c.lines, m)
	if len(c.lines) > 2*chatKeep {
		c.lines = slices.Clone(c.lines[len(c.lines)-chatKeep:])
	}
}

func (c *chatLog) add(m network.ChatMsg) error {
	c.keep(m)
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = c.f.Write(append(b, '\n'))
	return err
}

// recent is the latest chat, oldest first.
func (c *chatLog) recent() []network.ChatMsg {
	if len(c.lines) > chatKeep {
		return slices.Clone(c.lines[len(c.lines)-chatKeep:])
	}
	return slices.Clone(c.lines)
}

// recentFor is recent as station id may see it: what was sent to
// everyone, and what it sent or was sent itself.
func (c *chatLog) recentFor(id string) []network.ChatMsg {
	return slices.DeleteFunc(c.recent(), func(m network.ChatMsg) bool {
		return m.To != "" && m.To != id && m.From != id
	})
}

func (c *chatLog) close() error { return c.f.Close() }
