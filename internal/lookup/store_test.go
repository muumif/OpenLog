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
	case call == "K1ABC":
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
