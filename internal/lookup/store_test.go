package lookup

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// fakeService knows K1ABC, has no record of other calls and is offline
// while down is set.
type fakeService struct {
	asked map[string]int
	down  bool
}

func (f *fakeService) Lookup(_ context.Context, call string) (Result, error) {
	f.asked[call]++
	switch {
	case f.down:
		return Result{}, errors.New("no route to host")
	case call == "K1ABC", call == "VP8/K1ABC": // VP8/K1ABC: a slashed call with its own record
		return Result{Call: call, Name: "Joe", Grid: "FN42", Source: "QRZ.com"}, nil
	}
	return Result{}, ErrNotFound
}

// TestCacheAcrossRuns checks that answers are saved in the file, shown
// from it in a later run, asked again once per run, and used when the
// service is offline.
func TestCacheAcrossRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lookup-cache.db")
	ctx := context.Background()

	// First run: both calls are asked once, the second query is answered from memory.
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	svc := &fakeService{asked: map[string]int{}}
	c := &Cache{Service: svc, Store: st}
	if _, ok := c.Cached("K1ABC"); ok {
		t.Fatal("empty cache has K1ABC")
	}
	for i := 0; i < 2; i++ {
		if r, err := c.Lookup(ctx, "k1abc"); err != nil || r.Name != "Joe" {
			t.Fatalf("Lookup(K1ABC) = %+v, %v", r, err)
		}
		if _, err := c.Lookup(ctx, "ZZ9ZZZ"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Lookup(ZZ9ZZZ) error %v", err)
		}
	}
	if svc.asked["K1ABC"] != 1 || svc.asked["ZZ9ZZZ"] != 1 {
		t.Errorf("first run asked %v, want each call once", svc.asked)
	}
	st.Close()

	// Second run: the saved answers are there before asking; asking again still happens once.
	st, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc = &fakeService{asked: map[string]int{}}
	c = &Cache{Service: svc, Store: st}
	if e, ok := c.Cached("K1ABC"); !ok || e.Result.Grid != "FN42" || e.NotFound || e.Fetched.IsZero() {
		t.Errorf("saved K1ABC %+v %v", e, ok)
	}
	if e, ok := c.Cached("ZZ9ZZZ"); !ok || !e.NotFound {
		t.Errorf("saved ZZ9ZZZ %+v %v", e, ok)
	}
	if _, ok := c.Fresh("K1ABC"); ok {
		t.Error("K1ABC fresh before asking in this run")
	}
	c.Lookup(ctx, "K1ABC")
	c.Lookup(ctx, "K1ABC")
	if _, ok := c.Fresh("K1ABC"); !ok || svc.asked["K1ABC"] != 1 {
		t.Errorf("second run asked %v, want K1ABC once", svc.asked)
	}

	// Offline: the saved answer stands in, a call never seen gives the error.
	svc.down = true
	if r, err := c.Lookup(ctx, "ZZ9ZZZ"); !errors.Is(err, ErrNotFound) || r.Call != "" {
		t.Errorf("offline ZZ9ZZZ %+v, %v; want the saved not-found", r, err)
	}
	if _, err := c.Lookup(ctx, "W1XYZ"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("offline W1XYZ error %v, want the service's", err)
	}
}

// TestMemoryCache checks a Cache without a store: answers kept for the run.
func TestMemoryCache(t *testing.T) {
	svc := &fakeService{asked: map[string]int{}}
	c := &Cache{Service: svc}
	c.Lookup(context.Background(), "K1ABC")
	if e, ok := c.Cached("K1ABC"); !ok || e.Result.Name != "Joe" {
		t.Errorf("memory cache %+v %v", e, ok)
	}
	c.Lookup(context.Background(), "K1ABC")
	if svc.asked["K1ABC"] != 1 {
		t.Errorf("asked %d times", svc.asked["K1ABC"])
	}
}

// TestPortableCall checks that a call the service does not know with a
// portable part (/P, DL/ …) is asked again as the home call, kept under the
// call as typed, and that a slashed call with its own record is not.
func TestPortableCall(t *testing.T) {
	f := &fakeService{asked: map[string]int{}}
	c := &Cache{Service: f}
	ctx := context.Background()
	for _, call := range []string{"K1ABC/P", "dl/k1abc/p", "K1ABC/QRP"} {
		r, err := c.Lookup(ctx, call)
		if err != nil || r.Name != "Joe" {
			t.Errorf("%s: %+v %v", call, r, err)
		}
	}
	if f.asked["K1ABC"] != 1 || f.asked["K1ABC/P"] != 1 || f.asked["DL/K1ABC/P"] != 1 {
		t.Errorf("asked %v: the home call once, each portable call once", f.asked)
	}
	if _, err := c.Lookup(ctx, "K1ABC/P"); err != nil || f.asked["K1ABC/P"] != 1 {
		t.Errorf("second lookup asked again: %v %v", f.asked, err)
	}
	// saved answers fall back to the home call; this run's answers do not,
	// so a slashed call with its own record is still asked
	if e, ok := c.Cached("K1ABC/M"); !ok || e.Result.Name != "Joe" {
		t.Errorf("Cached(K1ABC/M) = %+v %v", e, ok)
	}
	if _, ok := c.Fresh("VP8/K1ABC"); ok {
		t.Error("Fresh(VP8/K1ABC) answered from K1ABC")
	}
	// a slashed call with its own record is answered as is
	if r, err := c.Lookup(ctx, "VP8/K1ABC"); err != nil || r.Call != "VP8/K1ABC" {
		t.Errorf("VP8/K1ABC: %+v %v", r, err)
	}
	// unknown everywhere: not found, and the home call asked once
	if _, err := c.Lookup(ctx, "ZZ9ZZZ/P"); !errors.Is(err, ErrNotFound) || f.asked["ZZ9ZZZ"] != 1 {
		t.Errorf("ZZ9ZZZ/P: %v asked %v", err, f.asked)
	}
	if _, ok := c.Fresh("ZZ9ZZZ/P"); !ok {
		t.Error("not-found answer not kept")
	}
}
