package app

import (
	"context"
	"errors"
	"strings"

	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/lookup"
)

// CallRating says how many sources know a callsign: the check partials
// list (master.scp) and the QRZ.com / HamQTH lookup. The entry line
// shows it as a thin border.
type CallRating string

// Call ratings.
const (
	RatingNone    CallRating = ""        // nothing to rate: not a callsign
	RatingKnown   CallRating = "known"   // every available source knows it (green)
	RatingPartly  CallRating = "partly"  // one of the two sources knows it (yellow)
	RatingUnknown CallRating = "unknown" // no source knows it (red)
)

// RateCall rates a callsign. The check partials list is asked for the
// call and its base call (K1ABC for DL/K1ABC/P), the lookup service for
// the base call. When no lookup service is set up, or it cannot be
// reached, the list alone decides: known or unknown. The lookup may
// take a while; call RateCall off the UI thread.
func (st *Station) RateCall(ctx context.Context, call string) CallRating {
	call = strings.ToUpper(strings.TrimSpace(call))
	if !cty.IsValidCallsign(call) {
		return RatingNone
	}
	base := cty.BaseCall(call)
	online, ok := st.lookupKnows(ctx, base)
	return st.rate(call, online, ok)
}

// RateCallCached is RateCall without the network: the lookup service's
// saved answer stands in for asking it. ok is false when a lookup service
// is set up but has no saved answer for the call.
func (st *Station) RateCallCached(call string) (rating CallRating, ok bool) {
	call = strings.ToUpper(strings.TrimSpace(call))
	if !cty.IsValidCallsign(call) {
		return RatingNone, true
	}
	svc := st.Lookup
	if svc == nil {
		return st.rate(call, false, false), true
	}
	e, saved := svc.Cached(cty.BaseCall(call))
	if !saved {
		return RatingNone, false
	}
	return st.rate(call, !e.NotFound && e.Result.Call != "", true), true
}

// rate combines the check partials list with the lookup answer (online;
// asked false when there was no answer).
func (st *Station) rate(call string, online, asked bool) CallRating {
	listed := st.Session.KnownCall(call) || st.Session.KnownCall(cty.BaseCall(call))
	switch {
	case !asked:
		if listed {
			return RatingKnown
		}
		return RatingUnknown
	case listed && online:
		return RatingKnown
	case listed || online:
		return RatingPartly
	}
	return RatingUnknown
}

// lookupKnows asks the lookup service whether it has a record for call;
// ok is false when there is no service or it gave no answer.
func (st *Station) lookupKnows(ctx context.Context, call string) (found, ok bool) {
	svc := st.Lookup
	if svc == nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	r, err := svc.Lookup(ctx, call)
	switch {
	case err == nil:
		return r.Call != "", true
	case errors.Is(err, lookup.ErrNotFound):
		return false, true
	}
	return false, false
}

// KnownCall reports whether the check partials list holds call.
func (s *Session) KnownCall(call string) bool {
	s.mu.Lock()
	db := s.SCP
	s.mu.Unlock()
	return db != nil && db.Contains(call)
}
