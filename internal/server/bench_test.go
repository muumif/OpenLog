package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/qso"
)

// The network benchmarks, by QSOs in the log. Run them alone and with a
// fixed count, as each iteration makes the log grow:
//
//	go test -run XXX -bench 'Put|Tuning|Station|During' -benchtime 40x ./internal/server
//	go test -run XXX -bench '^BenchmarkUpload' -benchtime 1x ./internal/server

var benchSizes = []int{500, 5000, 20000}

// benchServer serves a log of n QSOs.
func benchServer(b *testing.B, n int) *Server {
	srv := newTestServer(b, "")
	in := make([]*qso.QSO, n)
	for i := range in {
		in[i] = benchQSO(i).QSO()
	}
	if _, err := srv.Session().Merge(in); err != nil {
		b.Fatal(err)
	}
	if err := srv.OpenLog(srv.Status().Log); err != nil { // journals them
		b.Fatal(err)
	}
	return srv
}

func benchQSO(i int) *network.WireQSO {
	w := wireQSO(i)
	w.Time = time.Date(2026, 5, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
	return w
}

// benchClient is a station that reads and drops what the server sends.
func benchClient(b *testing.B, srv *Server) (*network.Conn, *client) {
	c := rawStation(b, srv, "RAW")
	go func() {
		for {
			if _, err := c.Read(0); err != nil {
				return
			}
		}
	}()
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for cl := range srv.clients {
		if cl.id == "RAW" {
			return c, cl
		}
	}
	b.Fatal("not connected")
	return nil, nil
}

func bySize(b *testing.B, f func(b *testing.B, n int)) {
	for _, n := range benchSizes {
		b.Run(fmt.Sprint(n), func(b *testing.B) { f(b, n) })
	}
}

// BenchmarkPut stores one QSO that a station logged.
func BenchmarkPut(b *testing.B) {
	bySize(b, func(b *testing.B, n int) {
		srv := benchServer(b, n)
		_, cl := benchClient(b, srv)
		b.ResetTimer()
		for i := range b.N {
			srv.handle(cl, network.Message{Kind: network.KindPut, QSO: benchQSO(n + 10 + i)})
		}
	})
}

// BenchmarkTuning handles a station's change of frequency.
func BenchmarkTuning(b *testing.B) {
	bySize(b, func(b *testing.B, n int) {
		srv := benchServer(b, n)
		_, cl := benchClient(b, srv)
		b.ResetTimer()
		for i := range b.N {
			srv.handle(cl, network.Message{Kind: network.KindInfo, Info: &network.StationInfo{FreqHz: int64(i)}})
		}
	})
}

// BenchmarkStationLog logs a QSO at a station of the network: what the
// operator waits for.
func BenchmarkStationLog(b *testing.B) {
	bySize(b, func(b *testing.B, n int) {
		srv := benchServer(b, n)
		st := join(b, srv, "RUN", "")
		b.ResetTimer()
		for i := range b.N {
			e := app.Entry{Call: benchQSO(i).Call, FreqKHz: 14025, Mode: "CW", Rcvd: "14"}
			if _, err := st.ses().Log(e); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkUpload has a station come back with n QSOs logged offline.
func BenchmarkUpload(b *testing.B) {
	for _, n := range []int{2000, 12000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				srv := newTestServer(b, "")
				st := join(b, srv, "RUN", "")
				st.net().SetOnline(false)
				waitFor(b, "offline", func() bool { return st.net().Status().State == app.NetOffline })
				in := make([]*qso.QSO, n)
				for i := range in {
					in[i] = benchQSO(i).QSO()
				}
				if _, err := st.ses().Merge(in); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				st.net().SetOnline(true)
				for st.net().Status().Pending > 0 {
					time.Sleep(5 * time.Millisecond)
				}
			}
			b.ReportMetric(float64(n*b.N)/b.Elapsed().Seconds(), "QSOs/s")
		})
	}
}

// BenchmarkLogDuringUpload logs a QSO and waits for its ack while another
// station uploads.
func BenchmarkLogDuringUpload(b *testing.B) {
	srv := newTestServer(b, "")
	st := join(b, srv, "MULT", "")
	c, _ := benchClient(b, srv)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if c.Send(network.Message{Kind: network.KindPut, QSO: benchQSO(i)}) != nil {
				return
			}
			if i > 1000 {
				time.Sleep(time.Millisecond) // the queue stays full, not endless
			}
		}
	}()
	time.Sleep(300 * time.Millisecond)
	b.ResetTimer()
	for i := range b.N {
		if _, err := st.ses().Log(app.Entry{Call: fmt.Sprintf("G%dABC", i%10), FreqKHz: 14025, Mode: "CW", Rcvd: "1"}); err != nil {
			b.Fatal(err)
		}
		for st.net().Status().Pending > 0 {
			time.Sleep(time.Millisecond)
		}
	}
}
