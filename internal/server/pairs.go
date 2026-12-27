package server

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/muumif/openlog/internal/network"
)

// RadioPair is a station that follows the radio of another.
type RadioPair struct {
	Station string // follows, having no radio of its own
	From    string // shares its radio's frequency and mode
}

// RadioPairs lists the paired stations by station ID.
func (s *Server) RadioPairs() []RadioPair {
	from := s.Config().RadioFrom
	out := make([]RadioPair, 0, len(from))
	for _, id := range slices.Sorted(maps.Keys(from)) {
		out = append(out, RadioPair{Station: id, From: from[id]})
	}
	return out
}

// PairRadio makes a station follow the frequency and mode of the station
// from; "" ends its pairing. Neither has to be connected.
func (s *Server) PairRadio(station, from string) error {
	cfg := s.Config()
	pairs := maps.Clone(cfg.RadioFrom) // the server's own map is never changed
	if pairs == nil {
		pairs = map[string]string{}
	}
	pairs[strings.ToUpper(strings.TrimSpace(station))] = from
	cfg.RadioFrom = pairs
	return s.SetConfig(cfg)
}

// cleanPairs checks Config.RadioFrom and returns it with upper-case
// station IDs and without empty pairs.
func cleanPairs(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for id, from := range in {
		id, from = strings.ToUpper(strings.TrimSpace(id)), strings.ToUpper(strings.TrimSpace(from))
		if from == "" {
			continue
		}
		if !network.ValidStationID(id) || !network.ValidStationID(from) {
			return nil, errors.New(network.ReasonBadID)
		}
		out[id] = from
	}
	for id := range out {
		at := out[id]
		for range out { // a chain has at most len(out) links
			if at == id {
				return nil, errors.New("stations cannot follow each other's radio in a circle")
			}
			at = out[at]
		}
	}
	return out, nil
}
