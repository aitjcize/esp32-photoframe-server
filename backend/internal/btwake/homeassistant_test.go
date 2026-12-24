package btwake

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func fakeHomeAssistant(t *testing.T, code int, answer string) (*HomeAssistant, *[]string) {
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+body["mac"]+" "+body["mode"])
		if code == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return &HomeAssistant{URL: srv.URL + "/", Token: "secret"}, &requests
}

func reply(status string) string {
	return `{"changed_states":[],"service_response":{"status":"` + status + `","error":"why"}}`
}

func TestWakerPrefersHomeAssistant(t *testing.T) {
	timedOut := context.DeadlineExceeded
	for name, tc := range map[string]struct {
		code   int
		answer string
		local  error // what the server's own adapter answers
		tried  bool  // whether it is asked
		want   error // nil for a wake, errAny for one with no name
	}{
		"sent":                       {200, reply("sent"), nil, false, nil},
		"busy":                       {200, reply("busy"), nil, false, ErrBusy},
		"may have been sent":         {200, reply("failed"), nil, false, errAny},
		"unknown status":             {200, reply("later"), nil, false, errAny},
		"not JSON":                   {200, "<html>", nil, false, errAny},
		"error while waking":         {500, "", nil, false, errAny},
		"redirect":                   {302, "", nil, false, errAny},
		"out of reach":               {200, reply("unreachable"), nil, true, nil},
		"out of reach, no adapter":   {200, reply("unreachable"), ErrNoAdapter, true, ErrOutOfReach},
		"out of reach of both":       {200, reply("unreachable"), timedOut, true, timedOut},
		"old integration":            {400, "", nil, true, nil},
		"token refused":              {401, "", nil, true, nil},
		"no access as an app":        {403, "", nil, true, nil},
		"Home Assistant not running": {502, "", nil, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			ha, requests := fakeHomeAssistant(t, tc.code, tc.answer)
			tried := false
			wake := Waker(func() *HomeAssistant { return ha }, func(_ context.Context, gotMAC, mode string) error {
				tried = true
				require.Equal(t, mac+ModeLink, gotMAC+mode)
				return tc.local
			})
			err := wake(t.Context(), mac, ModeLink)
			switch tc.want {
			case nil:
				require.NoError(t, err)
			case errAny:
				require.Error(t, err)
			default:
				require.ErrorIs(t, err, tc.want)
				if !errors.Is(tc.want, timedOut) {
					require.Equal(t, tc.want.Error(), Reason(err))
				}
			}
			require.Equal(t, tc.tried, tried)
			require.Equal(t, []string{"POST /api/services/esp32_photoframe/wake?return_response " + mac + " link"}, *requests)
		})
	}
}

var errAny = errors.New("any")

func TestWakerSuggestsTheIntegration(t *testing.T) {
	for name, tc := range map[string]struct {
		code  int
		local error
		hint  bool
	}{
		"no adapter":                 {400, ErrNoAdapter, true},
		"no bus":                     {400, ErrNoBus, true},
		"out of the adapter's range": {400, context.DeadlineExceeded, true},
		"BlueZ failure":              {400, errAny, true},
		"busy":                       {400, ErrBusy, false},
		"module in use":              {400, ErrConnected, false},
		"module not released":        {400, ErrRelease, false},
		"Home Assistant is down":     {502, ErrNoAdapter, false},
		"token refused":              {401, ErrNoAdapter, false},
	} {
		t.Run(name, func(t *testing.T) {
			ha, _ := fakeHomeAssistant(t, tc.code, "")
			err := Waker(func() *HomeAssistant { return ha }, func(context.Context, string, string) error { return tc.local })(t.Context(), mac, ModePulse)
			require.ErrorIs(t, err, tc.local)
			for _, reason := range []string{Reason(err), (&AsleepError{Err: err}).Error()} {
				require.Contains(t, reason, Reason(tc.local))
				if tc.hint {
					require.Contains(t, reason, "install or update its ESP32 PhotoFrame integration")
				} else {
					require.NotContains(t, reason, "integration")
				}
			}
		})
	}
}

func TestWakerWithoutHomeAssistant(t *testing.T) {
	stopped, _ := fakeHomeAssistant(t, 200, "")
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	stopped.URL = gone.URL
	for name, ha := range map[string]*HomeAssistant{
		"none":         nil,
		"stopped":      stopped,
		"not a server": {URL: "homeassistant.local", Token: "secret"},
	} {
		t.Run(name, func(t *testing.T) {
			wake := Waker(func() *HomeAssistant { return ha }, func(context.Context, string, string) error { return ErrConnected })
			require.ErrorIs(t, wake(t.Context(), mac, ModeLink), ErrConnected)
		})
	}
}

func TestWakerGivesUpWithItsCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body) // only then does it notice a caller leaving
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	wake := Waker(func() *HomeAssistant { return &HomeAssistant{URL: srv.URL} }, func(context.Context, string, string) error {
		t.Error("woken a second time")
		return nil
	})
	require.ErrorIs(t, wake(ctx, mac, ModeLink), context.Canceled)
}

func TestHomeAssistantCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		code   int
		answer string
		want   error
	}{
		"ready":           {200, `[{"domain":"light","services":{}},{"domain":"esp32_photoframe","services":{"wake":{}}}]`, nil},
		"old integration": {200, `[{"domain":"esp32_photoframe","services":{"rotate":{}}}]`, ErrHomeAssistantService},
		"no integration":  {200, `[{"domain":"other","services":{"wake":{}}}]`, ErrHomeAssistantService},
		"wrong token":     {401, "", ErrHomeAssistantToken},
		"other server":    {200, "<html>", ErrHomeAssistantOffline},
		"not found":       {404, "", ErrHomeAssistantOffline},
	} {
		t.Run(name, func(t *testing.T) {
			ha, requests := fakeHomeAssistant(t, tc.code, tc.answer)
			if tc.want == nil {
				require.NoError(t, ha.Check(t.Context()))
			} else {
				require.ErrorIs(t, ha.Check(t.Context()), tc.want)
			}
			require.Equal(t, []string{"GET /api/services  "}, *requests)
		})
	}
	require.ErrorIs(t, (&HomeAssistant{URL: "ftp://x"}).Check(t.Context()), ErrHomeAssistantAddress)
}
