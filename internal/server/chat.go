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

// chatLog is the network chat: appended to a file beside the log, the
// latest lines kept in memory.
type chatLog struct {
	f     *os.File
	lines []network.ChatMsg
}

func openChat(path string) (*chatLog, error) {
	c := &chatLog{}
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var m network.ChatMsg
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				c.keep(m)
			}
		}
		f.Close()
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	c.f = f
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

func (c *chatLog) close() error { return c.f.Close() }
