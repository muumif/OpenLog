package keyer

import (
	"testing"
	"time"
)

func TestParisTiming(t *testing.T) {
	// "PARIS " is 50 dit units long.
	tm := Timing{WPM: 20}
	if got, want := Duration("PARIS ", tm), 50*tm.DitLength(); got != want {
		t.Errorf("PARIS = %v, want %v", got, want)
	}
	if !Encodable("CQ TEST K1XM/P") || Encodable("Ä") {
		t.Error("Encodable")
	}
}

func TestSplitSpeed(t *testing.T) {
	runs := splitSpeed("5NN ++14--TU")
	if len(runs) != 3 || runs[1].delta != 2 || runs[1].text != "14" || runs[2].delta != 0 {
		t.Errorf("%+v", runs)
	}
	_ = time.Second
}
