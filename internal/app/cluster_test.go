package app

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// fakeCluster serves one telnet session: a login prompt, then the lines.
func fakeCluster(t *testing.T, prompt string, lines ...string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if prompt != "" {
			c.Write([]byte("\xff\xfb\x01" + prompt))
		}
		call, _ := bufio.NewReader(c).ReadString('\n')
		if prompt == "" && strings.TrimSpace(call) != "SM7IUN" {
			return // a silent node only answers its callsign
		}
		for _, l := range lines {
			c.Write([]byte(l))
		}
		time.Sleep(time.Second)
	}()
	return ln.Addr().String()
}

// TestClusterLines checks that a connected cluster's output reaches the
// session events the cluster window shows.
func TestClusterLines(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewLog(d, filepath.Join(t.TempDir(), "c.dxl"), "CQWW", scoring.Station{Call: "SM7IUN"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := StartStation(s, config.Defaults())
	defer st.Close()
	events := s.Events.Subscribe()

	// A prompt with no trailing space, and a node that ends lines with a bare CR.
	addr := fakeCluster(t, "Enter your callsign:", "Hello SM7IUN, this is TEST-1\r",
		"DX de K1TTT:     14025.0  DL1ABC       CW 599                    1234Z\r",
		"SM7IUN de TEST-1 28-Oct-2026 1235Z >")
	if err := st.ConnectCluster(addr); err != nil {
		t.Fatal(err)
	}
	var got []string
	timeout := time.After(3 * time.Second)
	for len(got) < 4 { // prompt, greeting, spot, node prompt (shown after a pause)
		select {
		case ev := <-events:
			if ev.Type == "cluster_line" {
				got = append(got, ev.Data.(string))
			}
		case <-timeout:
			t.Fatalf("cluster lines received: %q", got)
		}
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "Enter your callsign:") || !strings.Contains(all, "Hello SM7IUN") {
		t.Errorf("lines %q", got)
	}
}

// TestClusterSilentNode covers nodes like VE7CC that show no prompt and
// wait for the callsign: it is sent after a few seconds of silence.
func TestClusterSilentNode(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewLog(d, filepath.Join(t.TempDir(), "c.dxl"), "CQWW", scoring.Station{Call: "SM7IUN"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := StartStation(s, config.Defaults())
	defer st.Close()
	events := s.Events.Subscribe()
	addr := fakeCluster(t, "", "Hello SM7IUN, this is SILENT-1\r\n")
	if err := st.ConnectCluster(addr); err != nil {
		t.Fatal(err)
	}
	var got []string
	timeout := time.After(8 * time.Second)
	for !strings.Contains(strings.Join(got, "\n"), "Hello SM7IUN") {
		select {
		case ev := <-events:
			if ev.Type == "cluster_line" {
				got = append(got, ev.Data.(string))
			}
		case <-timeout:
			t.Fatalf("lines from a silent node: %q", got)
		}
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "*** Connected to") || !strings.Contains(all, "*** No login prompt") {
		t.Errorf("status lines missing: %q", got)
	}
}
