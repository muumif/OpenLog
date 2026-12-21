package app

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/qso"
)

// ErrNoRecording is returned by PlayRecording for a QSO logged while the
// recorder was not running.
var ErrNoRecording = errors.New("no recording of this QSO")

// RecordingDir is the folder a log's recordings go in: a folder named
// after the log inside the recorder folder setting, or inside
// "recordings" beside the log when the setting is empty. Recording
// numbers are per log, so logs never share a folder.
func RecordingDir(logPath, dir string) string {
	if logPath == "" {
		return ""
	}
	stem := strings.TrimSuffix(filepath.Base(logPath), filepath.Ext(logPath))
	if dir == "" {
		dir = filepath.Join(filepath.Dir(logPath), "recordings")
	}
	return filepath.Join(dir, stem)
}

// newRecorder sets up the recorder from the settings; it publishes an
// EventRecorder on every change.
func newRecorder(s *Session, cfg config.Settings) *audio.Recorder {
	c := cfg.Recorder
	r := &audio.Recorder{
		Dir:         RecordingDir(s.Store.Path(), c.Dir),
		Radio:       c.RadioDevice,
		Mic:         c.MicDevice,
		BitrateKbps: c.BitrateKbps,
		FileLen:     time.Duration(c.FileMinutes) * time.Minute,
	}
	r.OnChange = func() { s.Events.Publish(EventRecorder, r.State()) }
	return r
}

// RecorderState is the recorder's state for its window.
func (st *Station) RecorderState() audio.RecorderState { return st.Recorder.State() }

// PlayRecording plays the recording of a QSO from a little before it
// was logged.
func (st *Station) PlayRecording(q qso.QSO) error {
	if q.RecFile <= 0 {
		return ErrNoRecording
	}
	return audio.PlayAt(st.Recorder.Dir, q.RecFile, q.RecPos)
}
