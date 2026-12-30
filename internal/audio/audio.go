// Package audio provides the digital voice keyer (DVK) and the contest
// recorder. Audio I/O is delegated to external programs (afplay/aplay/
// ffplay for playback, ffmpeg for recording) so the core stays pure Go.
package audio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// DefaultPlayer returns a playback command for this OS.
func DefaultPlayer() string {
	switch runtime.GOOS {
	case "darwin":
		return "afplay"
	case "windows":
		return "powershell -c (New-Object Media.SoundPlayer '%s').PlaySync()"
	}
	return "aplay"
}

// DVK plays prerecorded voice messages F1.wav ... F12.wav from Dir.
type DVK struct {
	Dir    string
	Player string // command; "%s" is replaced by the file, else the file is appended
	// PTT keys the transmitter before a message and unkeys it after; a
	// message started while another plays keeps it keyed between them.
	PTT func(on bool) error

	mu     sync.Mutex
	cancel context.CancelFunc
	plays  int // counts Play calls; only the latest one unkeys
}

// ErrNoMessage is returned when the message file does not exist.
var ErrNoMessage = errors.New("voice message file not found")

// File returns the path of message key ("F1", "F2", "INS" ...), trying .wav and .mp3.
func (d *DVK) File(key string) (string, error) {
	for _, ext := range []string{".wav", ".mp3"} {
		p := filepath.Join(d.Dir, strings.ToUpper(key)+ext)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNoMessage, key)
}

// Play plays a message, keying PTT for its duration; a new Play stops the previous.
func (d *DVK) Play(key string) error {
	path, err := d.File(key)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	if d.cancel != nil {
		d.cancel() // the message playing: its end must not unkey this one
	}
	d.plays++
	play := d.plays
	d.cancel = cancel
	d.mu.Unlock()
	cmd := command(ctx, d.Player, path)
	if d.PTT != nil {
		d.PTT(true)
	}
	if err := cmd.Start(); err != nil {
		d.finished(play, cancel)
		return err
	}
	go func() {
		cmd.Wait()
		d.finished(play, cancel)
	}()
	return nil
}

// finished ends playback number play: it unkeys, unless a newer message
// has started meanwhile.
func (d *DVK) finished(play int, cancel context.CancelFunc) {
	cancel()
	d.mu.Lock()
	latest := play == d.plays
	if latest {
		d.cancel = nil
	}
	d.mu.Unlock()
	if latest && d.PTT != nil {
		d.PTT(false)
	}
}

// Stop aborts playback (Esc).
func (d *DVK) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
}

func command(ctx context.Context, tpl, file string) *exec.Cmd {
	if tpl == "" {
		tpl = DefaultPlayer()
	}
	var args []string
	if strings.Contains(tpl, "%s") {
		args = strings.Fields(strings.ReplaceAll(tpl, "%s", file))
	} else {
		args = append(strings.Fields(tpl), file)
	}
	return exec.CommandContext(ctx, args[0], args[1:]...)
}

// Playing reports whether a message is playing.
func (d *DVK) Playing() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cancel != nil
}
