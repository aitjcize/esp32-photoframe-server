package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTelegramServiceRestart(t *testing.T) {
	var getMe atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			getMe.Add(1)
			if strings.Contains(r.URL.Path, "/botbad/") {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
				return
			}
			w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Frame"}}`))
		default:
			// getUpdates: nothing new; answer at once so Stop is prompt.
			w.Write([]byte(`{"ok":true,"result":[]}`))
		}
	}))
	defer api.Close()
	fakeHosts(t, map[string]*httptest.Server{"api.telegram.org": api})

	db := setupGoogleDB(t)
	svc := NewTelegramService(db, t.TempDir(), settingsWith(t, nil), nil)

	svc.Restart("")
	assert.Nil(t, svc.bot, "no token, no bot")

	svc.Restart("bad")
	assert.Nil(t, svc.bot, "a rejected token leaves the bot stopped")

	svc.Restart("good")
	assert.NotNil(t, svc.bot)
	first := svc.bot
	svc.Restart("good")
	assert.NotSame(t, first, svc.bot, "a restart replaces the running bot")

	svc.Restart("")
	assert.Nil(t, svc.bot)
	assert.EqualValues(t, 3, getMe.Load())
}
