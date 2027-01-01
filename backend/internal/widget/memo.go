package widget

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

// memoRoom is what all that is remembered may take in memory.
const memoRoom = 24 << 20

// memo remembers what widgets answered to each step of drawing them, so that a
// preview only opens a page for a widget that changed. The key is all that led
// to the answer: its page, and each step so far.
type memo struct {
	mu    sync.Mutex
	known map[string]*list.Element
	used  list.List // The latest first
	size  int
}

type answer struct {
	key  string
	said []byte
}

func (m *memo) get(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	one := m.known[key]
	if one == nil {
		return nil, false
	}
	m.used.MoveToFront(one)
	return one.Value.(answer).said, true
}

func (m *memo) add(key string, said []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.known == nil {
		m.known = map[string]*list.Element{}
	}
	if m.known[key] != nil {
		return
	}
	m.known[key] = m.used.PushFront(answer{key, said})
	for m.size += len(said); m.size > memoRoom; {
		oldest := m.used.Remove(m.used.Back()).(answer)
		delete(m.known, oldest.key)
		m.size -= len(oldest.said)
	}
}

// after is the key of what comes after key.
func after(key, step string) string {
	sum := sha256.Sum256([]byte(key + "\n" + step))
	return hex.EncodeToString(sum[:])
}
