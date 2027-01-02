package service

import (
	"sync"
	"time"
)

// recent remembers what was fetched for a while, the newest first. Two who ask
// for the same at once get it from one fetch.
type recent[T any] struct {
	keep time.Duration
	most int

	mu   sync.Mutex
	kept map[string]*fetched[T]
}

type fetched[T any] struct {
	at   time.Time
	once sync.Once
	got  T
	err  error
}

func (r *recent[T]) get(key string, fetch func() (T, error)) (T, error) {
	r.mu.Lock()
	one := r.kept[key]
	if one == nil || time.Since(one.at) > r.keep {
		delete(r.kept, key)
		if r.kept == nil {
			r.kept = map[string]*fetched[T]{}
		}
		if len(r.kept) >= r.most {
			delete(r.kept, oldest(r.kept, func(f *fetched[T]) time.Time { return f.at }))
		}
		one = &fetched[T]{at: time.Now()}
		r.kept[key] = one
	}
	r.mu.Unlock()
	one.once.Do(func() { one.got, one.err = fetch() })
	if one.err != nil {
		// Asked again next time
		r.mu.Lock()
		if r.kept[key] == one {
			delete(r.kept, key)
		}
		r.mu.Unlock()
	}
	return one.got, one.err
}

// renew fetches it also if there is one.
func (r *recent[T]) renew(key string, fetch func() (T, error)) (T, error) {
	r.mu.Lock()
	delete(r.kept, key)
	r.mu.Unlock()
	return r.get(key, fetch)
}

func oldest[T any](kept map[string]T, at func(T) time.Time) string {
	first := ""
	for key, one := range kept {
		if first == "" || at(one).Before(at(kept[first])) {
			first = key
		}
	}
	return first
}
