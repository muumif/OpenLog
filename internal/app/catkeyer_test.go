package app

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/scoring"
)

// civRadio answers CI-V over TCP like an IC-9700: echo, then FB (OK), or
// the frequency for 0x03.
func civRadio(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				codec := radio.NewIcom("fake", 0xA2)
				var buf []byte
				tmp := make([]byte, 256)
				for {
					n, err := c.Read(tmp)
					if err != nil {
						return
					}
					buf = append(buf, tmp[:n]...)
					frames, rest := codec.Split(buf)
					buf = append(buf[:0], rest...)
					for _, f := range frames {
						c.Write(f)
						reply := []byte{0xFB}
						if f[4] == 0x03 {
							reply = append([]byte{0x03}, radio.BCD(144065000)...)
						}
						c.Write(append(append([]byte{0xFE, 0xFE, 0xE0, 0xA2}, reply...), 0xFD))
					}
				}
			}()
		}
	}()
	return "tcp:" + ln.Addr().String()
}

// TestCATKeyerRestart saves a CAT keyer the way the settings dialog does:
// the station closes and a new one starts with keyer type cat. The radio
// answers at once, as an IC-9700 on USB does; its first answer used to
// reach the UDP broadcaster before the station had made it.
func TestCATKeyerRestart(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "k.opl"), "CQWW", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cfg := config.Defaults()
	cfg.Radios[0].Model, cfg.Radios[0].Port = "Icom IC-9700", civRadio(t)
	st := StartStation(s, cfg)
	time.Sleep(300 * time.Millisecond)
	st.Close()
	cfg.Keyer.Type = "cat"
	st = StartStation(s, cfg)
	defer st.Close()
	if st.Keyer == nil {
		t.Fatal("no CAT keyer")
	}
	if err := st.Keyer.SetSpeed(30); err != nil {
		t.Fatal(err)
	}
	if err := st.Keyer.Send("CQ TEST"); err != nil {
		t.Fatal(err)
	}
	if err := st.Keyer.Abort(); err != nil {
		t.Fatal(err)
	}
}
