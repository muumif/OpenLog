package audio

import (
	"bufio"
	"errors"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

// InputFormat is the ffmpeg input format the recorder captures with:
// AVFoundation on macOS, DirectShow on Windows, PulseAudio (also served
// by PipeWire) on Linux when pactl is there, else ALSA.
func InputFormat() string {
	switch runtime.GOOS {
	case "darwin":
		return "avfoundation"
	case "windows":
		return "dshow"
	}
	if _, err := exec.LookPath("pactl"); err == nil {
		return "pulse"
	}
	return "alsa"
}

// ListInputs names the audio capture devices the recorder can use, for
// the radio and microphone settings. program is ffmpeg ("" from PATH).
func ListInputs(program string) ([]string, error) {
	if program == "" {
		program = "ffmpeg"
	}
	switch InputFormat() {
	case "avfoundation":
		out, err := exec.Command(program, "-hide_banner", "-f", "avfoundation", "-list_devices", "true", "-i", "").CombinedOutput()
		return listed(parseAVFoundation(string(out)), err) // ffmpeg exits 1 after listing
	case "dshow":
		cmd := exec.Command(program, "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
		hideConsole(cmd)
		out, err := cmd.CombinedOutput()
		return listed(parseDShow(string(out)), err)
	case "pulse":
		out, err := exec.Command("pactl", "list", "sources", "short").Output()
		if err != nil {
			return nil, err
		}
		return parsePactl(string(out)), nil
	}
	out, err := exec.Command("arecord", "-L").Output()
	if err != nil {
		return nil, errors.New("no audio devices: neither pactl nor arecord found")
	}
	return parseArecord(string(out)), nil
}

// listed returns the devices found, or the error when none were.
func listed(devices []string, err error) ([]string, error) {
	if len(devices) == 0 && err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("ffmpeg not found: install ffmpeg to record")
		}
		return nil, err
	}
	return devices, nil
}

var (
	avDevice   = regexp.MustCompile(`\]\s*\[\d+\]\s*(.+)$`)
	dshowAudio = regexp.MustCompile(`"([^"]+)"\s*\(audio\)`)
	dshowName  = regexp.MustCompile(`\]\s*"([^"]+)"\s*$`)
)

// parseAVFoundation picks the audio devices from ffmpeg's AVFoundation
// listing: the "[n] name" lines after "AVFoundation audio devices:".
func parseAVFoundation(out string) []string {
	var devs []string
	audio := false
	for sc := bufio.NewScanner(strings.NewReader(out)); sc.Scan(); {
		line := sc.Text()
		switch {
		case strings.Contains(line, "audio devices:"):
			audio = true
		case strings.Contains(line, "video devices:"):
			audio = false
		case audio:
			if m := avDevice.FindStringSubmatch(line); m != nil {
				devs = append(devs, strings.TrimSpace(m[1]))
			}
		}
	}
	return devs
}

// parseDShow picks the audio devices from ffmpeg's DirectShow listing:
// `"name" (audio)` in newer ffmpeg, the quoted names under "DirectShow
// audio devices" in older ones. Alternative (moniker) names are skipped.
func parseDShow(out string) []string {
	var devs []string
	audio := false
	for sc := bufio.NewScanner(strings.NewReader(out)); sc.Scan(); {
		line := sc.Text()
		if strings.Contains(line, "Alternative name") {
			continue
		}
		if m := dshowAudio.FindStringSubmatch(line); m != nil {
			devs = append(devs, m[1])
			continue
		}
		switch {
		case strings.Contains(line, "DirectShow audio devices"):
			audio = true
		case strings.Contains(line, "DirectShow video devices"):
			audio = false
		case audio:
			if m := dshowName.FindStringSubmatch(line); m != nil {
				devs = append(devs, m[1])
			}
		}
	}
	return devs
}

// parsePactl takes the source names (the second column) from
// "pactl list sources short". Monitors of outputs are kept: a radio's
// audio can come in through one.
func parsePactl(out string) []string {
	var devs []string
	for sc := bufio.NewScanner(strings.NewReader(out)); sc.Scan(); {
		if f := strings.Fields(sc.Text()); len(f) >= 2 {
			devs = append(devs, f[1])
		}
	}
	return devs
}

// parseArecord takes the device names from "arecord -L": the lines that
// are not indented descriptions, without the null device.
func parseArecord(out string) []string {
	var devs []string
	for sc := bufio.NewScanner(strings.NewReader(out)); sc.Scan(); {
		line := sc.Text()
		if line == "" || line[0] == ' ' || line[0] == '\t' || line == "null" {
			continue
		}
		devs = append(devs, strings.TrimSpace(line))
	}
	return devs
}
