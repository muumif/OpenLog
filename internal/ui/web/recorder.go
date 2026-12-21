package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/muumif/openlog/internal/audio"
)

// recorderView is the Recorder panel's state: the recorder's, with the
// bitrate (for the disk space an hour takes) and whether a device is
// chosen.
type recorderView struct {
	audio.RecorderState
	BitrateKbps int  `json:"bitrate_kbps"`
	Configured  bool `json:"configured"`
}

func (s *Server) recorderView() recorderView {
	c := s.Station.Settings.Recorder
	kbps := c.BitrateKbps
	if kbps <= 0 {
		kbps = audio.DefaultBitrate
	}
	return recorderView{RecorderState: s.Station.RecorderState(), BitrateKbps: kbps,
		Configured: c.RadioDevice != "" || c.MicDevice != ""}
}

func (s *Server) recorder(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.recorderView()) }

func (s *Server) recorderStart(w http.ResponseWriter, r *http.Request) {
	if err := s.Station.Recorder.Start(); err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, s.recorderView())
}

// recorderStop waits for ffmpeg to finish the file.
func (s *Server) recorderStop(w http.ResponseWriter, r *http.Request) {
	s.Station.Recorder.Stop()
	writeJSON(w, s.recorderView())
}

// playQSO plays a QSO's recording on this computer.
func (s *Server) playQSO(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	q, ok := s.Session.QSO(id)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("no QSO "+r.PathValue("id")))
		return
	}
	if err := s.Station.PlayRecording(*q); err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
