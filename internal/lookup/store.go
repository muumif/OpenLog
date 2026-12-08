package lookup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"

	"github.com/muumif/openlog/internal/cty"
)

// Entry is a remembered answer of a lookup service.
type Entry struct {
	Result   Result
	NotFound bool      // the service had no record of the call
	Fetched  time.Time // when the service gave the answer
}

// answer turns an entry into what Service.Lookup would have returned.
func (e Entry) answer() (Result, error) {
	if e.NotFound {
		return Result{}, ErrNotFound
	}
	return e.Result, nil
}

// Store keeps lookup answers in a SQLite file shared by all logs and
// runs, and remembers which calls were asked during this run. A Store
// without a file (NewMemoryStore) only does the latter.
type Store struct {
	db    *sql.DB
	mu    sync.Mutex
	fresh map[string]Entry // answered by the service during this run
}

// OpenStore opens or creates the answer file at path.
func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`create table if not exists answers (
call text primary key,
result text not null,
notfound integer not null,
fetched integer not null)`); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, fresh: map[string]Entry{}}, nil
}

// NewMemoryStore returns a Store that keeps answers for this run only.
func NewMemoryStore() *Store { return &Store{fresh: map[string]Entry{}} }

// Close closes the file.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Fresh returns the answer the service gave for call during this run.
func (s *Store) Fresh(call string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.fresh[strings.ToUpper(call)]
	return e, ok
}

// Get returns the newest known answer for call: from this run, else from
// the file.
func (s *Store) Get(call string) (Entry, bool) {
	call = strings.ToUpper(call)
	if e, ok := s.Fresh(call); ok {
		return e, true
	}
	if s.db == nil {
		return Entry{}, false
	}
	var (
		e        Entry
		result   string
		notFound int
		fetched  int64
	)
	err := s.db.QueryRow("select result, notfound, fetched from answers where call = ?", call).Scan(&result, &notFound, &fetched)
	if err != nil {
		return Entry{}, false
	}
	if json.Unmarshal([]byte(result), &e.Result) != nil {
		return Entry{}, false
	}
	e.NotFound, e.Fetched = notFound != 0, time.Unix(fetched, 0)
	return e, true
}

// Put records a fresh answer for call, in memory and in the file.
func (s *Store) Put(call string, e Entry) error {
	call = strings.ToUpper(call)
	s.mu.Lock()
	s.fresh[call] = e
	s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	result, err := json.Marshal(e.Result)
	if err != nil {
		return err
	}
	notFound := 0
	if e.NotFound {
		notFound = 1
	}
	_, err = s.db.Exec(`insert into answers (call, result, notfound, fetched) values (?, ?, ?, ?)
on conflict(call) do update set result = excluded.result, notfound = excluded.notfound, fetched = excluded.fetched`,
		call, string(result), notFound, e.Fetched.Unix())
	return err
}

// Cache answers lookups from its Store and asks the Service once per run
// for every call. Answers the service gives are kept; when the service
// cannot be reached, a saved answer is returned instead.
type Cache struct {
	Service Service
	Store   *Store // nil: a memory store is made on first use

	once sync.Once
}

func (c *Cache) store() *Store {
	c.once.Do(func() {
		if c.Store == nil {
			c.Store = NewMemoryStore()
		}
	})
	return c.Store
}

// Fresh returns the service's answer for call if it was asked this run.
// Only for the call as typed: a slashed call can have its own record.
func (c *Cache) Fresh(call string) (Entry, bool) { return c.store().Fresh(call) }

// Cached returns the saved answer for call, or for its home call
// (withHome), without asking the service.
func (c *Cache) Cached(call string) (Entry, bool) { return withHome(call, c.store().Get) }

// withHome answers for call from get, else for its home call ("ES5TV"
// for "ES5TV/P" or "OH/ES5TV") when that has a record: the databases list
// a portable call under the home call.
func withHome(call string, get func(string) (Entry, bool)) (Entry, bool) {
	if e, ok := get(call); ok {
		return e, true
	}
	if home := cty.BaseCall(call); home != strings.ToUpper(strings.TrimSpace(call)) {
		if e, ok := get(home); ok && !e.NotFound {
			return e, true
		}
	}
	return Entry{}, false
}

// Lookup returns this run's answer for call, or asks the service. A call
// the service does not know with a portable part (/P, DL/ …) is asked
// again as its home call; the answer is kept under the call as typed.
func (c *Cache) Lookup(ctx context.Context, call string) (Result, error) {
	call = strings.ToUpper(strings.TrimSpace(call))
	st := c.store()
	if e, ok := st.Fresh(call); ok {
		return e.answer()
	}
	r, err := c.Service.Lookup(ctx, call)
	if errors.Is(err, ErrNotFound) {
		if home := cty.BaseCall(call); home != call {
			r, err = c.Lookup(ctx, home) // no "/" left: asked at most once more
		}
	}
	switch {
	case err == nil:
		st.Put(call, Entry{Result: r, Fetched: time.Now()})
	case errors.Is(err, ErrNotFound):
		st.Put(call, Entry{NotFound: true, Fetched: time.Now()})
	default:
		if e, ok := withHome(call, st.Get); ok {
			return e.answer() // offline: the saved answer
		}
	}
	return r, err
}
