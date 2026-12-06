package network

import (
	"context"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

func TestServerClientSync(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	srv, err := Serve(ctx, "RUN", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a, err := Join(ctx, "MULT1", srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Join(ctx, "MULT2", srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := a.Send(Message{Kind: KindSync, QSO: &qso.QSO{Call: "K1XM", Band: "20"}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*Peer{srv, b} {
		for {
			select {
			case m := <-p.Incoming:
				if m.Kind != KindSync {
					continue
				}
				if m.From != "MULT1" || m.QSO.Call != "K1XM" {
					t.Errorf("%s got %+v", p.ID, m)
				}
			case <-ctx.Done():
				t.Fatalf("%s: no sync", p.ID)
			}
			break
		}
	}
	// number server
	if _, err := b.RequestNumber("20", "CW"); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case m := <-b.Incoming:
			if m.Kind == KindNumber {
				if m.Number != 1 && m.Number != 2 {
					t.Errorf("number %d", m.Number)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("no number")
		}
	}
}

func TestStationID(t *testing.T) {
	if !ValidStationID("STN_1") || ValidStationID("run 1") {
		t.Error("ValidStationID")
	}
}
