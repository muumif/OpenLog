package cluster

import "testing"

func TestFindNode(t *testing.T) {
	for _, tt := range []struct {
		name, host string
		port       int
		ok         bool
	}{
		{"rbn cw and rtty skimmers", "telnet.reversebeacon.net", 7000, true},
		{"VE7CC", "dxc.ve7cc.net", 23, true},
		{"dx.example.org:8000", "dx.example.org", 8000, true},
		{" dx.example.org:7300 ", "dx.example.org", 7300, true},
		{"nonode", "", 0, false},
		{"host:", "", 0, false},
		{":7300", "", 0, false},
		{"host:99999", "", 0, false},
	} {
		n, ok := FindNode(tt.name)
		if ok != tt.ok || n.Host != tt.host || n.Port != tt.port {
			t.Errorf("%q: %+v %v", tt.name, n, ok)
		}
		if ok && !n.UseDefaultLogin {
			t.Errorf("%q logs in without the station's call", tt.name)
		}
	}
	seen := map[string]bool{}
	for _, n := range Nodes {
		if seen[n.Name] || n.Host == "" || n.Port <= 0 {
			t.Errorf("node %+v", n)
		}
		seen[n.Name] = true
	}
}
