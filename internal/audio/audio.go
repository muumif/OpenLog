// Package audio provides the digital voice keyer (DVK) and the contest
// recorder. Audio I/O is delegated to external programs (afplay/aplay/
// ffplay for playback, sox/ffmpeg for recording) so the core stays pure Go.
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
	"time"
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
	PTT    func(on bool) error

	mu     sync.Mutex
	cancel context.CancelFunc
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
	d.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	d.cancel = cancel
	d.mu.Unlock()
	cmd := command(ctx, d.Player, path)
	if d.PTT != nil {
		d.PTT(true)
	}
	if err := cmd.Start(); err != nil {
		if d.PTT != nil {
			d.PTT(false)
		}
		return err
	}
	go func() {
		cmd.Wait()
		if d.PTT != nil {
			d.PTT(false)
		}
	}()
	return nil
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

// Recorder records the station audio into numbered files so each QSO can
// reference its recording (file index, offset seconds).
type Recorder struct {
	Dir     string
	Command string        // e.g. "sox -d -c 2 %s" or "ffmpeg -f avfoundation -i :0 %s"
	FileLen time.Duration // start a new file after this long (default 1h)

	mu      sync.Mutex
	index   int
	started time.Time
	cmd     *exec.Cmd
	cancel  context.CancelFunc
}

// Start begins recording.
func (r *Recorder) Start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return nil
	}
	if r.Command == "" {
		return errors.New("no recording command configured")
	}
	if r.FileLen <= 0 {
		r.FileLen = time.Hour
	}
	return r.startLocked()
}

func (r *Recorder) startLocked() error {
	r.index++
	path := filepath.Join(r.Dir, fmt.Sprintf("rec%05d.wav", r.index))
	ctx, cancel := context.WithCancel(context.Background())
	cmd := command(ctx, r.Command, path)
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	r.cmd, r.cancel, r.started = cmd, cancel, time.Now()
	go func(c *exec.Cmd) { c.Wait() }(cmd)
	time.AfterFunc(r.FileLen, r.rotate)
	return nil
}

func (r *Recorder) rotate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return
	}
	r.cancel()
	r.cmd = nil
	r.startLocked()
}

// Position returns the current file index and offset for tagging a QSO.
func (r *Recorder) Position() (index, seconds int, recording bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return 0, 0, false
	}
	return r.index, int(time.Since(r.started).Seconds()), true
}

// Stop ends recording.
func (r *Recorder) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		r.cancel()
	}
	r.cmd = nil
}

// PlayAt plays a recording from an offset (QSO playback), using ffplay.
func PlayAt(dir string, index, seconds int) error {
	path := filepath.Join(dir, fmt.Sprintf("rec%05d.wav", index))
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return exec.Command("ffplay", "-nodisp", "-autoexit", "-ss", fmt.Sprint(max(0, seconds-5)), path).Start()
}
