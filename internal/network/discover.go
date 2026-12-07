package network

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strconv"
	"time"
)

// probe is the discovery question a station broadcasts; servers answer
// with their ServerInfo as JSON, sent back to the asker only. Answering
// probes, rather than beaconing, lets any number of stations on one
// computer look for servers without sharing a UDP port.
const probe = "OPENLOG?"

// ServeDiscovery answers discovery probes on pc until it is closed.
// info gives the current answer.
func ServeDiscovery(pc net.PacketConn, info func() ServerInfo) {
	buf := make([]byte, 512)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if string(buf[:n]) != probe {
			continue
		}
		b, err := json.Marshal(info())
		if err == nil {
			pc.WriteTo(b, from)
		}
	}
}

// Discover asks the LAN for OpenLog servers and collects the answers
// for wait. It probes the broadcast address of every interface and this
// computer itself.
func Discover(ctx context.Context, wait time.Duration) ([]ServerInfo, error) {
	return DiscoverAt(ctx, wait, probeTargets(DiscoveryPort))
}

// DiscoverAt is Discover with the probe sent to targets (host:port).
func DiscoverAt(ctx context.Context, wait time.Duration, targets []string) ([]ServerInfo, error) {
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer pc.Close()
	for _, t := range targets {
		if ua, err := net.ResolveUDPAddr("udp4", t); err == nil {
			pc.WriteTo([]byte(probe), ua)
		}
	}
	deadline := time.Now().Add(wait)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	pc.SetReadDeadline(deadline)
	found := map[string]ServerInfo{}
	buf := make([]byte, 4096)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			break // deadline
		}
		var si ServerInfo
		if json.Unmarshal(buf[:n], &si) != nil || si.Proto == 0 {
			continue
		}
		host := from.String()
		if ua, ok := from.(*net.UDPAddr); ok {
			host = ua.IP.String()
		}
		si.Addr = net.JoinHostPort(host, strconv.Itoa(si.Port))
		key := si.Epoch + "|" + strconv.Itoa(si.Port)
		// One server answers on several interfaces: prefer a LAN address
		// to loopback, so other computers can be told the same address.
		if old, ok := found[key]; ok && !isLoopback(old.Addr) {
			continue
		}
		found[key] = si
	}
	out := make([]ServerInfo, 0, len(found))
	for _, si := range found {
		out = append(out, si)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Addr < out[j].Addr
	})
	return out, ctx.Err()
}

func isLoopback(addr string) bool {
	h, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// probeTargets are the limited broadcast address, each IPv4 interface's
// directed broadcast address and loopback, on port.
func probeTargets(port int) []string {
	p := strconv.Itoa(port)
	out := []string{net.JoinHostPort("255.255.255.255", p), net.JoinHostPort("127.0.0.1", p)}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			ip, mask := n.IP.To4(), n.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, net.JoinHostPort(b.String(), p))
		}
	}
	return out
}
