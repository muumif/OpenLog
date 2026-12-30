package radio

import (
	"sort"
	"strings"
)

// Model describes a supported transceiver and how to build its codec.
type Model struct {
	Name  string
	New   func() Codec
	Notes string
	// Baud is the radio's factory CAT rate, used when the port spec names
	// none (0: transport.DefaultBaud).
	Baud int
	// RTS raises RTS on a serial port: Yaesu radios with "CAT RTS" on (the
	// factory setting) ignore CAT while RTS is low.
	RTS bool
}

func kenwood(name string) Model {
	return Model{Name: name, New: func() Codec { return NewKenwood(name) }}
}

// elecraft builds an Elecraft model with the K3/K4 sub receiver: the
// Kenwood dialect, SB switching the sub receiver.
func elecraft(name string) Model {
	return Model{Name: name, New: func() Codec { return NewElecraft(name) }}
}

// yaesuNew builds a modern Yaesu ASCII model taking 9-digit frequencies
// (FTDX101, FT-991, FT-710 …); yaesu8 one taking 8 digits (FTDX5000,
// FTDX3000, FT-2000, FT-950 …). Both default to 4800 baud and RTS on, as the
// radios leave the factory.
func yaesuNew(name string) Model {
	return Model{Name: name, New: func() Codec { return NewYaesuCAT(name) }, Baud: 4800, RTS: true}
}

func yaesu8(name string) Model {
	return Model{Name: name, New: func() Codec { return NewYaesuCAT8(name) }, Baud: 4800, RTS: true}
}

// icom builds a CI-V model at the radio's factory default address (the
// address in its manual; the settings can override it).
func icom(name string, addr byte) Model {
	return Model{Name: name, New: func() Codec { return NewIcom(name, addr) }}
}

func yaesuOld(name string) Model {
	return Model{Name: name, New: func() Codec { return &YaesuLegacy{Family: name} }}
}

// models lists the supported radios by protocol family.
var models = []Model{
	// Kenwood dialect family
	kenwood("Kenwood"), kenwood("Kenwood TS-2000"), kenwood("Kenwood TS-480HX"), kenwood("Kenwood TS-480SAT"),
	kenwood("Kenwood TS-570S"), kenwood("Kenwood TS-590S"), kenwood("Kenwood TS-850S"), kenwood("Kenwood TS-870S"),
	kenwood("Kenwood TS-890S"), kenwood("Kenwood TS-990S"),
	kenwood("Elecraft K2"), elecraft("Elecraft K3"), elecraft("Elecraft K4"), kenwood("Elecraft KX2"), kenwood("Elecraft KX3"),
	kenwood("FlexRadio"), kenwood("Expert SunSDR2"), kenwood("Expert MB1"), kenwood("ELAD"), kenwood("Thetis"),
	kenwood("QRP Labs QCX"), kenwood("QRP Labs QMX"), kenwood("LAB599 TX-500"), kenwood("RGO One"),
	kenwood("TenTec Argonaut V"), kenwood("TenTec Argonaut VI"), kenwood("TenTec Eagle"), kenwood("TenTec Omni VII"), kenwood("TenTec Orion"),
	kenwood("Xiegu G90"), kenwood("Xiegu G106"), kenwood("Xiegu G108"), kenwood("Xiegu X5105"), kenwood("Xiegu X6100"), kenwood("Xiegu X6200"),
	// Modern Yaesu ASCII
	yaesu8("Yaesu FT-450D"), yaesuNew("Yaesu FT-710"), yaesuNew("Yaesu FT-891"), yaesu8("Yaesu FT-950"),
	yaesuNew("Yaesu FT-991"), yaesu8("Yaesu FT-2000"), yaesuNew("Yaesu FTDX10"), yaesuNew("Yaesu FTDX101D"),
	yaesuNew("Yaesu FTDX101MP"), yaesu8("Yaesu FTDX1200"), yaesu8("Yaesu FTDX3000"), yaesu8("Yaesu FTDX5000"),
	yaesu8("Yaesu FTDX9000"), yaesuNew("Yaesu FTX-1"),
	// Legacy Yaesu binary
	yaesuOld("Yaesu FT-100D"), yaesuOld("Yaesu FT-817ND"), yaesuOld("Yaesu FT-818"), yaesuOld("Yaesu FT-847"),
	yaesuOld("Yaesu FT-857D"), yaesuOld("Yaesu FT-897"), yaesuOld("Yaesu FT-900"), yaesuOld("Yaesu FT-920"),
	yaesuOld("Yaesu FT-990"), yaesuOld("Yaesu FT-1000"), yaesuOld("Yaesu FT-1000D"), yaesuOld("Yaesu FT-1000MP"),
	yaesuOld("Yaesu FT-1000MP Mark-V"),
	// Icom CI-V, factory default addresses. Which optional queries a radio
	// answers is found out at run time (Icom.Poll).
	// current HF/VHF transceivers
	icom("Icom IC-705", 0xA4), icom("Icom IC-905", 0xAC), icom("Icom IC-7100", 0x88), icom("Icom IC-7300", 0x94),
	icom("Icom IC-7300MK2", 0xB6), icom("Icom IC-7610", 0x98), icom("Icom IC-7760", 0xB2), icom("Icom IC-7850", 0x8E),
	icom("Icom IC-7851", 0x8E), icom("Icom IC-9700", 0xA2),
	// earlier HF transceivers
	icom("Icom IC-78", 0x62), icom("Icom IC-703", 0x68), icom("Icom IC-706", 0x48), icom("Icom IC-706MKII", 0x4E),
	icom("Icom IC-706MKIIG", 0x58), icom("Icom IC-707", 0x3E), icom("Icom IC-718", 0x5E), icom("Icom IC-725", 0x28),
	icom("Icom IC-726", 0x30), icom("Icom IC-728", 0x38), icom("Icom IC-729", 0x3A), icom("Icom IC-735", 0x04),
	icom("Icom IC-736", 0x40), icom("Icom IC-737", 0x3C), icom("Icom IC-738", 0x44), icom("Icom IC-746", 0x56),
	icom("Icom IC-746PRO", 0x66), icom("Icom IC-751", 0x1C), icom("Icom IC-756", 0x50), icom("Icom IC-756PRO", 0x5C),
	icom("Icom IC-756PRO2", 0x64), icom("Icom IC-756PRO3", 0x6E), icom("Icom IC-761", 0x1E), icom("Icom IC-765", 0x2C),
	icom("Icom IC-775", 0x46), icom("Icom IC-781", 0x26), icom("Icom IC-7000", 0x70), icom("Icom IC-7200", 0x76),
	icom("Icom IC-7400", 0x66), icom("Icom IC-7410", 0x80), icom("Icom IC-7600", 0x7A), icom("Icom IC-7700", 0x74),
	icom("Icom IC-7800", 0x6A), icom("Icom IC-9100", 0x7C),
	// VHF/UHF transceivers
	icom("Icom IC-271", 0x20), icom("Icom IC-275", 0x10), icom("Icom IC-375", 0x12), icom("Icom IC-471", 0x22),
	icom("Icom IC-475", 0x14), icom("Icom IC-575", 0x16), icom("Icom IC-820", 0x42), icom("Icom IC-821", 0x4C),
	icom("Icom IC-910H", 0x60), icom("Icom IC-970", 0x2E), icom("Icom IC-1271", 0x24), icom("Icom IC-1275", 0x18),
	// Network protocol radios
	{Name: "TCI", New: func() Codec { return &TCI{} }, Notes: "Expert/Thetis/AetherSDR TCI over WebSocket"},
}

// Models returns all supported models sorted by name.
func Models() []Model {
	out := append([]Model(nil), models...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Lookup finds a model by case-insensitive name.
func Lookup(name string) (Model, bool) {
	for _, m := range models {
		if strings.EqualFold(m.Name, name) {
			return m, true
		}
	}
	return Model{}, false
}
