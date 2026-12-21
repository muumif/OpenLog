package audio

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBitrate is the recorder's MP3 bitrate (kbps) when none is set.
const DefaultBitrate = 64

// Bitrates are the MP3 bitrates (kbps) offered in the settings.
var Bitrates = []int{32, 48, 64, 96, 128, 192}

// MBPerHour is the disk space one hour of recording takes at a bitrate
// in kbps, in megabytes (10^6 bytes).
func MBPerHour(kbps int) float64 { return float64(kbps) * 3600 / 8 / 1000 }

// ErrNoDevice is returned by Start when neither the radio's audio nor
// the microphone is chosen.
var ErrNoDevice = errors.New("choose the radio audio or the microphone in Settings → Recorder")

// Recorder records the station audio with ffmpeg into numbered MP3 files
// in Dir (rec00001.mp3, rec00002.mp3 …), starting a new file every
// FileLen. With both devices set the radio is the left channel and the
// microphone the right; with one, the file is mono. A QSO is tagged with
// Position and played back with PlayAt. Numbering continues after the
// files already in Dir, so earlier tags stay valid.
type Recorder struct {
	Dir         string
	Radio, Mic  string        // capture devices, as ListInputs names them
	BitrateKbps int           // 0: DefaultBitrate
	FileLen     time.Duration // 0: one hour
	Program     string        // "": ffmpeg from PATH
	Format      string        // ffmpeg input format; "": InputFormat()
	OnChange    func()        // told, on any goroutine, when recording starts, stops or fails

	mu       sync.Mutex
	on       bool          // between Start and Stop (or a failure)
	started  time.Time     // when Start began this run
	last     time.Duration // the length of the last run, shown once stopped
	index    int           // the current (or last) file
	fileFrom time.Time     // when the current file started
	proc     *recProc
	timer    *time.Timer
	err      error // why the last run failed
}

// RecorderState is what the recorder window shows.
type RecorderState struct {
	Recording bool   `json:"recording"`
	Seconds   int    `json:"seconds"` // length of this run, or of the last one once stopped
	File      string `json:"file"`    // the current or last file's name
	Error     string `json:"error,omitempty"`
}

// recProc is one running ffmpeg, writing one file.
type recProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{} // closed when the process has exited
	errs  *tailWriter
}

// Start begins recording; it does nothing while recording.
func (r *Recorder) Start() error {
	r.mu.Lock()
	if r.on {
		r.mu.Unlock()
		return nil
	}
	err := ErrNoDevice
	if r.Radio != "" || r.Mic != "" {
		r.on, r.started, r.err = true, time.Now(), nil
		if err = r.startLocked(); err != nil {
			r.on = false
		}
	}
	r.err = err
	r.mu.Unlock()
	r.changed()
	return err
}

// Stop ends recording, letting ffmpeg finish the file.
func (r *Recorder) Stop() {
	r.mu.Lock()
	if !r.on {
		r.mu.Unlock()
		return
	}
	p := r.proc
	r.endLocked()
	r.mu.Unlock()
	if p != nil {
		p.stop()
	}
	r.changed()
}

// Position is the current file and the seconds into it, for tagging a
// QSO; ok is false when not recording.
func (r *Recorder) Position() (index, seconds int, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.proc == nil {
		return 0, 0, false
	}
	return r.index, int(time.Since(r.fileFrom).Seconds()), true
}

// State is the recorder's state for its window.
func (r *Recorder) State() RecorderState {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := RecorderState{Recording: r.on, Seconds: int(r.last.Seconds())}
	if r.on {
		s.Seconds = int(time.Since(r.started).Seconds())
	}
	if r.index > 0 {
		s.File = fileName(r.index, ".mp3")
	}
	if r.err != nil {
		s.Error = r.err.Error()
	}
	return s
}

// endLocked marks the run over.
func (r *Recorder) endLocked() {
	r.on, r.proc = false, nil
	r.last = time.Since(r.started)
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *Recorder) changed() {
	if r.OnChange != nil {
		r.OnChange()
	}
}

// startLocked starts ffmpeg on the next file.
func (r *Recorder) startLocked() error {
	if r.Dir == "" {
		return errors.New("no folder for recordings")
	}
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	r.index = max(r.index, lastIndex(r.Dir)) + 1
	prog := r.Program
	if prog == "" {
		prog = "ffmpeg"
	}
	cmd := exec.Command(prog, r.args(filepath.Join(r.Dir, fileName(r.index, ".mp3")))...)
	hideConsole(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	p := &recProc{cmd: cmd, stdin: stdin, done: make(chan struct{}), errs: &tailWriter{}}
	cmd.Stderr = p.errs
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s not found: install ffmpeg to record", prog)
		}
		return err
	}
	r.proc, r.fileFrom = p, time.Now()
	go func() {
		err := cmd.Wait()
		close(p.done)
		r.exited(p, err)
	}()
	fileLen := r.FileLen
	if fileLen <= 0 {
		fileLen = time.Hour
	}
	r.timer = time.AfterFunc(fileLen, r.rotate)
	return nil
}

// exited ends the run when ffmpeg stops by itself (a device unplugged,
// a device name it does not know).
func (r *Recorder) exited(p *recProc, err error) {
	r.mu.Lock()
	if r.proc != p { // stopped or rotated by us
		r.mu.Unlock()
		return
	}
	r.endLocked()
	msg := p.errs.lastLine()
	if msg == "" && err != nil {
		msg = err.Error()
	}
	if msg == "" {
		msg = "ffmpeg exited"
	}
	r.err = errors.New("recording stopped: " + msg)
	r.mu.Unlock()
	r.changed()
}

// rotate closes the current file and starts the next.
func (r *Recorder) rotate() {
	r.mu.Lock()
	old := r.proc
	if !r.on || old == nil {
		r.mu.Unlock()
		return
	}
	r.proc = nil
	r.mu.Unlock()
	old.stop() // before the next starts: some devices take one reader only
	r.mu.Lock()
	if r.on && r.proc == nil {
		if err := r.startLocked(); err != nil {
			r.endLocked()
			r.err = err
		}
	}
	r.mu.Unlock()
	r.changed()
}

// stop asks ffmpeg to finish the file ("q" on its input), and kills it
// if it has not within five seconds.
func (p *recProc) stop() {
	io.WriteString(p.stdin, "q")
	p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		p.cmd.Process.Kill()
		<-p.done
	}
}

// args is the ffmpeg command line recording into path.
func (r *Recorder) args(path string) []string {
	format := r.Format
	if format == "" {
		format = InputFormat()
	}
	kbps := r.BitrateKbps
	if kbps <= 0 {
		kbps = DefaultBitrate
	}
	a := []string{"-hide_banner", "-loglevel", "error"}
	var n int
	for _, d := range []string{r.Radio, r.Mic} {
		if d != "" {
			a = append(a, "-f", format, "-i", inputName(format, d))
			n++
		}
	}
	if n == 2 {
		a = append(a, "-filter_complex",
			"[0:a]aresample=48000,aformat=channel_layouts=mono[r];"+
				"[1:a]aresample=48000,aformat=channel_layouts=mono[m];"+
				"[r][m]amerge=inputs=2[a]",
			"-map", "[a]")
	} else {
		a = append(a, "-ac", "1")
	}
	return append(a, "-c:a", "libmp3lame", "-b:a", strconv.Itoa(kbps)+"k", "-y", path)
}

// inputName is how ffmpeg's input format names a capture device.
func inputName(format, device string) string {
	switch format {
	case "avfoundation":
		return ":" + device // ":name" is an audio-only input
	case "dshow":
		return "audio=" + device
	}
	return device
}

// fileName is the name of recording file index.
func fileName(index int, ext string) string { return fmt.Sprintf("rec%05d%s", index, ext) }

// recExts are the recording file types PlayAt looks for: the recorder's
// MP3 and the WAV of recordings made elsewhere.
var recExts = []string{".mp3", ".wav"}

// lastIndex is the highest recording number among the files in dir.
func lastIndex(dir string) int {
	entries, _ := os.ReadDir(dir)
	last := 0
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		if len(stem) != 8 || !strings.HasPrefix(stem, "rec") || !containsFold(recExts, ext) {
			continue
		}
		if n, err := strconv.Atoi(stem[3:]); err == nil && n > last {
			last = n
		}
	}
	return last
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// RecordingFile is the file of recording index in dir, of either type.
func RecordingFile(dir string, index int) (string, error) {
	for _, ext := range recExts {
		p := filepath.Join(dir, fileName(index, ext))
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("recording %s not found in %s", fileName(index, ".mp3"), dir)
}

// PlayAt plays recording index from five seconds before seconds (a
// QSO's tag), with ffplay.
func PlayAt(dir string, index, seconds int) error {
	path, err := RecordingFile(dir, index)
	if err != nil {
		return err
	}
	cmd := exec.Command("ffplay", "-nodisp", "-autoexit", "-loglevel", "error",
		"-ss", strconv.Itoa(max(0, seconds-5)), path)
	hideConsole(cmd)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("ffplay not found: install ffmpeg to play recordings")
		}
		return err
	}
	go cmd.Wait()
	return nil
}

// tailWriter keeps the end of what a process writes, for its error.
type tailWriter struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(p), nil
}

// lastLine is the last line written that is not blank.
func (t *tailWriter) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(t.buf)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
