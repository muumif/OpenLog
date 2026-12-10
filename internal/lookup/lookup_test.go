package lookup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestServices reads QRZ.com's and HamQTH's XML answers: the fields
// shown, the photo and the call's page on the service.
func TestServices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/qrz" && q.Get("username") != "":
			w.Write([]byte(`<QRZDatabase><Session><Key>k1</Key></Session></QRZDatabase>`))
		case r.URL.Path == "/qrz":
			w.Write([]byte(`<QRZDatabase><Callsign><call>oh2bh</call><fname>Martti</fname><name>Laine</name>` +
				`<addr2>Espoo</addr2><country>Finland</country><grid>KP20</grid>` +
				`<image>https://cdn-xml.qrz.com/h/oh2bh/photo.jpg</image></Callsign><Session><Key>k1</Key></Session></QRZDatabase>`))
		case q.Get("u") != "":
			w.Write([]byte(`<HamQTH><session><session_id>s1</session_id></session></HamQTH>`))
		default:
			w.Write([]byte(`<HamQTH><session><session_id>s1</session_id></session><search><callsign>es5tv</callsign>` +
				`<nick>Tonno</nick><qth>Tartu</qth><picture>https://www.hamqth.com/userfiles/e/es/es5tv/_profile/es5tv.jpg</picture></search></HamQTH>`))
		}
	}))
	defer srv.Close()

	for _, c := range []struct {
		svc              Service
		call, name, page string
		image            string
	}{
		{&QRZ{User: "u", Password: "p", Endpoint: srv.URL + "/qrz"}, "OH2BH", "Martti Laine",
			"https://www.qrz.com/db/OH2BH", "https://cdn-xml.qrz.com/h/oh2bh/photo.jpg"},
		{&HamQTH{User: "u", Password: "p", Endpoint: srv.URL + "/hamqth"}, "ES5TV", "Tonno",
			"https://www.hamqth.com/ES5TV", "https://www.hamqth.com/userfiles/e/es/es5tv/_profile/es5tv.jpg"},
	} {
		r, err := c.svc.Lookup(context.Background(), c.call)
		if err != nil {
			t.Fatal(err)
		}
		if r.Call != c.call || r.Name != c.name || r.Image != c.image || r.Page() != c.page {
			t.Errorf("%s: %+v, page %q", c.call, r, r.Page())
		}
	}
	if p := (Result{Call: "K1ABC", Source: "fake"}).Page(); p != "" {
		t.Errorf("page of another source: %q", p)
	}
}
