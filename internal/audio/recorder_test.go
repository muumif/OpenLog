package audio

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeFFmpeg writes a script that acts as ffmpeg: it creates the output
// file (the last argument) and records until "q" arrives on its input;
// with fail set it complains and exits at once.
func fakeFFmpeg(t *testing.T, fail bool) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in for ffmpeg")
	}
	body := `for a; do out="$a"; done; : > "$out"; read -n 1 c; echo done >> "$out"`
	if fail {
		body = `echo "first line" >&2; echo "pulse: no such device" >&2; exit 1`
	}
	p := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(p, []byte("#!/bin/bash\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// waitFor polls until cond holds, failing after two seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRecorderArgs(t *testing.T) {
	both := (&Recorder{Radio: "radio", Mic: "mic", BitrateKbps: 96, Format: "pulse"}).args("/r/rec00001.mp3")
	want := []string{"-hide_banner", "-loglevel", "error", "-f", "pulse", "-i", "radio", "-f", "pulse", "-i", "mic"}
	if !slices.Equal(both[:len(want)], want) {
		t.Errorf("inputs: %q", both)
	}
	if i := slices.Index(both, "-filter_complex"); i < 0 || !strings.Contains(both[i+1], "amerge=inputs=2") {
		t.Errorf("radio and mic not merged into two channels: %q", both)
	}
	if tail := both[len(both)-6:]; !slices.Equal(tail, []string{"-c:a", "libmp3lame", "-b:a", "96k", "-y", "/r/rec00001.mp3"}) {
		t.Errorf("output: %q", tail)
	}

	mic := (&Recorder{Mic: "Built-in", Format: "avfoundation"}).args("x.mp3")
	if !slices.Contains(mic, ":Built-in") || !slices.Contains(mic, "-ac") || !slices.Contains(mic, "64k") || slices.Contains(mic, "-filter_complex") {
		t.Errorf("mic only on macOS: %q", mic)
	}
	if radio := (&Recorder{Radio: "USB Audio CODEC", Format: "dshow"}).args("x.mp3"); !slices.Contains(radio, "audio=USB Audio CODEC") {
		t.Errorf("DirectShow device: %q", radio)
	}
}

func TestMBPerHour(t *testing.T) {
	for kbps, mb := range map[int]float64{64: 28.8, 128: 57.6, 32: 14.4} {
		if got := MBPerHour(kbps); got != mb {
			t.Errorf("MBPerHour(%d) = %v, want %v", kbps, got, mb)
		}
	}
}

func TestRecorderStartStop(t *testing.T) {
	dir := t.TempDir()
	// Earlier recordings: numbering continues after them.
	for _, n := range []string{"rec00003.wav", "rec00001.mp3", "notes.txt"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	var mu sync.Mutex
	changes := 0
	r := &Recorder{Dir: dir, Mic: "mic", Program: fakeFFmpeg(t, false), OnChange: func() { mu.Lock(); changes++; mu.Unlock() }}
	if _, _, ok := r.Position(); ok {
		t.Fatal("Position before Start")
	}
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	if idx, _, ok := r.Position(); !ok || idx != 4 {
		t.Fatalf("Position = %d, %v; want file 4", idx, ok)
	}
	if s := r.State(); !s.Recording || s.File != "rec00004.mp3" || s.Error != "" {
		t.Fatalf("State = %+v", s)
	}
	r.Stop()
	data, err := os.ReadFile(filepath.Join(dir, "rec00004.mp3"))
	if err != nil || string(data) != "done\n" {
		t.Fatalf("ffmpeg was not asked to finish the file: %q, %v", data, err)
	}
	if s := r.State(); s.Recording || s.File != "rec00004.mp3" {
		t.Errorf("after Stop: %+v", s)
	}
	mu.Lock()
	if changes != 2 {
		t.Errorf("OnChange called %d times, want 2", changes)
	}
	mu.Unlock()
	if p, err := RecordingFile(dir, 3); err != nil || filepath.Base(p) != "rec00003.wav" {
		t.Errorf("RecordingFile(3) = %q, %v", p, err)
	}
	if _, err := RecordingFile(dir, 9); err == nil {
		t.Error("RecordingFile(9) found a file that does not exist")
	}
}

func TestRecorderRotates(t *testing.T) {
	dir := t.TempDir()
	r := &Recorder{Dir: dir, Radio: "radio", Program: fakeFFmpeg(t, false), FileLen: 50 * time.Millisecond}
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a third file", func() bool { idx, _, _ := r.Position(); return idx >= 3 })
	r.Stop()
	for _, n := range []string{"rec00001.mp3", "rec00002.mp3"} {
		if data, _ := os.ReadFile(filepath.Join(dir, n)); string(data) != "done\n" {
			t.Errorf("%s not finished before the next file: %q", n, data)
		}
	}
	if s := r.State(); s.Recording || s.Error != "" {
		t.Errorf("after Stop: %+v", s)
	}
}

func TestRecorderFailures(t *testing.T) {
	r := &Recorder{Dir: t.TempDir()}
	if err := r.Start(); err != ErrNoDevice {
		t.Errorf("no devices: %v", err)
	}
	if s := r.State(); s.Recording || s.Error == "" {
		t.Errorf("state without devices: %+v", s)
	}

	r = &Recorder{Dir: t.TempDir(), Mic: "mic", Program: filepath.Join(t.TempDir(), "no-ffmpeg")}
	if err := r.Start(); err == nil || !strings.Contains(err.Error(), "install ffmpeg") {
		t.Errorf("missing ffmpeg: %v", err)
	}

	// ffmpeg exits by itself (a bad device): the run ends with its last line.
	done := make(chan struct{}, 4)
	r = &Recorder{Dir: t.TempDir(), Mic: "nope", Program: fakeFFmpeg(t, true), OnChange: func() { done <- struct{}{} }}
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the failure", func() bool { return !r.State().Recording })
	if s := r.State(); s.Error != "recording stopped: pulse: no such device" {
		t.Errorf("error = %q", s.Error)
	}
	if _, _, ok := r.Position(); ok {
		t.Error("Position after failure")
	}
}

func TestParseDevices(t *testing.T) {
	av := `[AVFoundation indev @ 0x7f] AVFoundation video devices:
[AVFoundation indev @ 0x7f] [0] FaceTime HD Camera
[AVFoundation indev @ 0x7f] [1] Capture screen 0
[AVFoundation indev @ 0x7f] AVFoundation audio devices:
[AVFoundation indev @ 0x7f] [0] USB Audio CODEC
[AVFoundation indev @ 0x7f] [1] MacBook Pro Microphone
: Input/output error`
	if got := parseAVFoundation(av); !slices.Equal(got, []string{"USB Audio CODEC", "MacBook Pro Microphone"}) {
		t.Errorf("avfoundation: %q", got)
	}

	newer := `[dshow @ 0001] "Integrated Camera" (video)
[dshow @ 0001]   Alternative name "@device_pnp_\\?\usb#vid"
[dshow @ 0001] "Microphone (USB Audio CODEC )" (audio)
[dshow @ 0001]   Alternative name "@device_cm_{33D9A762}\wave_{1}"
[dshow @ 0001] "Line In (Realtek(R) Audio)" (audio)`
	if got := parseDShow(newer); !slices.Equal(got, []string{"Microphone (USB Audio CODEC )", "Line In (Realtek(R) Audio)"}) {
		t.Errorf("dshow: %q", got)
	}
	older := `[dshow @ 0002] DirectShow video devices (some may be both video and audio devices)
[dshow @ 0002]  "Integrated Camera"
[dshow @ 0002] DirectShow audio devices
[dshow @ 0002]  "Microphone (Realtek)"
[dshow @ 0002]     Alternative name "@device_cm_{X}"`
	if got := parseDShow(older); !slices.Equal(got, []string{"Microphone (Realtek)"}) {
		t.Errorf("older dshow: %q", got)
	}

	pactl := "47\talsa_output.usb-Burr-Brown.analog-stereo.monitor\tPipeWire\ts16le 2ch 48000Hz\tSUSPENDED\n" +
		"48\talsa_input.usb-Burr-Brown.analog-stereo\tPipeWire\ts16le 2ch 48000Hz\tRUNNING\n"
	if got := parsePactl(pactl); !slices.Equal(got, []string{"alsa_output.usb-Burr-Brown.analog-stereo.monitor", "alsa_input.usb-Burr-Brown.analog-stereo"}) {
		t.Errorf("pactl: %q", got)
	}

	arecord := "null\n    Discard all samples\ndefault\n    Default Audio Device\nhw:CARD=CODEC,DEV=0\n    USB Audio CODEC, USB Audio\n"
	if got := parseArecord(arecord); !slices.Equal(got, []string{"default", "hw:CARD=CODEC,DEV=0"}) {
		t.Errorf("arecord: %q", got)
	}
}
