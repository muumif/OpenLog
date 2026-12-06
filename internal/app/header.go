package app

import (
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/scoring"
)

// Extra header keys OpenLog stores alongside the standard ones.
const (
	hdrAssisted    = "ContestAssisted"
	hdrTransmitter = "ContestTransmitter"
	hdrBand        = "ContestBand"
	hdrTime        = "ContestTime"
	hdrCountry     = "AddressCountry"
	hdrLocation    = "Location"
)

// stationFromHeader maps a log header to the station configuration.
func stationFromHeader(h map[string]string) scoring.Station {
	return scoring.Station{
		Call: h[logstore.HdrCallsign], Operators: h[logstore.HdrContestOperators], OpName: h[logstore.HdrContestOPName],
		Exchange: h[logstore.HdrExchange], State: h[logstore.HdrState], Grid: h[logstore.HdrGridSquare],
		CQZone: h[logstore.HdrWAZZone], ITUZone: h[logstore.HdrITUZone], DXCC: h[logstore.HdrDXCCPrefix],
		Category: h[logstore.HdrContestCategory], Class: h[logstore.HdrContestClass], Power: h[logstore.HdrContestPower],
		Overlay: h[logstore.HdrContestOverlay], StationCat: h[logstore.HdrContestStation], Mode: h[logstore.HdrContestMode],
		Assisted: h[hdrAssisted], Transmitter: h[hdrTransmitter], Band: h[hdrBand], TimeCat: h[hdrTime],
		Email: h[logstore.HdrEmail], Club: h[logstore.HdrClub], Name: h[logstore.HdrName],
		Address: [3]string{h[logstore.HdrAddress1], h[logstore.HdrAddress2], h[logstore.HdrAddress3]},
		City:    h[logstore.HdrAddressCity], Zip: h[logstore.HdrAddressZip], AddrState: h[logstore.HdrAddressState],
		Country: h[hdrCountry], Location: h[hdrLocation],
	}
}

// headerFromStation is the inverse of stationFromHeader. The contest is
// stored by its CONTESTNAME, which is how .dxn logs name their contest.
func headerFromStation(def *contest.Definition, s scoring.Station) map[string]string {
	return map[string]string{
		logstore.HdrContestName: def.Name(), logstore.HdrCallsign: s.Call, logstore.HdrContestOperators: s.Operators,
		logstore.HdrContestOPName: s.OpName, logstore.HdrExchange: s.Exchange, logstore.HdrState: s.State,
		logstore.HdrGridSquare: s.Grid, logstore.HdrWAZZone: s.CQZone, logstore.HdrITUZone: s.ITUZone,
		logstore.HdrDXCCPrefix: s.DXCC, logstore.HdrContestCategory: s.Category, logstore.HdrContestClass: s.Class,
		logstore.HdrContestPower: s.Power, logstore.HdrContestOverlay: s.Overlay, logstore.HdrContestStation: s.StationCat,
		logstore.HdrContestMode: s.Mode, hdrAssisted: s.Assisted, hdrTransmitter: s.Transmitter, hdrBand: s.Band,
		hdrTime: s.TimeCat, logstore.HdrEmail: s.Email, logstore.HdrClub: s.Club, logstore.HdrName: s.Name,
		logstore.HdrAddress1: s.Address[0], logstore.HdrAddress2: s.Address[1], logstore.HdrAddress3: s.Address[2],
		logstore.HdrAddressCity: s.City, logstore.HdrAddressZip: s.Zip, logstore.HdrAddressState: s.AddrState,
		hdrCountry: s.Country, hdrLocation: s.Location,
	}
}
