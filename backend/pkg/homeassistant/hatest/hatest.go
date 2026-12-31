// Package hatest is a Home Assistant for tests.
package hatest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
)

const Token = "a-test-token"

// Home answers with what is in Answers, by path.
type Home struct {
	Server  *httptest.Server
	mu      sync.Mutex
	answers map[string]string
	down    bool
	asked   []string
}

// New starts one with these answers, by path, such as "/api/states/sun.sun".
func New(t *testing.T, answers map[string]string) *Home {
	h := &Home{answers: answers}
	h.Server = httptest.NewServer(h)
	t.Cleanup(h.Server.Close)
	return h
}

func (h *Home) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, r.Method+" "+r.URL.RequestURI())
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/history/period/") {
		path = "/api/history/period"
	}
	answer, ok := h.answers[path]
	switch {
	case h.down:
		w.WriteHeader(http.StatusBadGateway)
	case r.Header.Get("Authorization") != "Bearer "+Token:
		w.WriteHeader(http.StatusUnauthorized)
	case !ok:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.Write([]byte(answer))
	}
}

// Set changes an answer.
func (h *Home) Set(path, answer string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.answers[path] = answer
}

// Down makes it stop answering, or answer again.
func (h *Home) Down(down bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.down = down
}

// Asked are the requests so far.
func (h *Home) Asked() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.asked...)
}

// Client is one for it.
func (h *Home) Client() *homeassistant.Client {
	return &homeassistant.Client{URL: h.Server.URL, Token: Token}
}
