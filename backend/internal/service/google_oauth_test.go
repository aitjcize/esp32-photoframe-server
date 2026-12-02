package service

import (
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// fakeGoogle serves Google's token endpoint, userinfo and the Calendar API.
type fakeGoogle struct {
	tokenSrv, apiSrv *httptest.Server
	calendarStatus   atomic.Int32
	userinfoStatus   atomic.Int32
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	f := &fakeGoogle{}
	f.tokenSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("code") != "good" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Write([]byte(`{"access_token":"at","refresh_token":"rt","token_type":"Bearer","expires_in":3600}`))
	}))
	f.apiSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer at", r.Header.Get("Authorization"))
		switch {
		case r.URL.Path == "/oauth2/v2/userinfo":
			if s := f.userinfoStatus.Load(); s != 0 {
				w.WriteHeader(int(s))
				return
			}
			w.Write([]byte(`{"email":"me@example.com"}`))
		case r.URL.Path == "/calendar/v3/users/me/calendarList":
			if s := f.calendarStatus.Load(); s != 0 {
				w.WriteHeader(int(s))
				return
			}
			w.Write([]byte(`{"items":[{"id":"primary-id","summary":"Me","primary":true}]}`))
		case strings.HasPrefix(r.URL.Path, "/calendar/v3/calendars/"):
			now := time.Now()
			fmt.Fprintf(w, `{"items":[{"summary":"Dinner","start":{"dateTime":%q},"end":{"dateTime":%q}}]}`,
				now.Add(time.Hour).Format(time.RFC3339), now.Add(2*time.Hour).Format(time.RFC3339))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.tokenSrv.Close)
	t.Cleanup(f.apiSrv.Close)
	fakeHosts(t, map[string]*httptest.Server{
		"oauth2.googleapis.com": f.tokenSrv,
		"www.googleapis.com":    f.apiSrv,
	})
	return f
}

func TestGoogleCalendarSignInRecordsTheAccountAndListsCalendars(t *testing.T) {
	f := newFakeGoogle(t)
	db := setupGoogleDB(t)
	m := newGoogleManager(t, db, staticGoogleConfig{id: "cid", secret: "cs"})
	conn := mkConnection(t, db, model.SourceGoogleCalendar, "Cal", struct{}{})
	cal, err := m.Calendar(conn.ID)
	require.NoError(t, err)

	_, err = cal.Calendars()
	assert.ErrorIs(t, err, ErrCalendarNotConnected)
	_, err = cal.TodayEvents("", "UTC")
	assert.ErrorIs(t, err, ErrCalendarNotConnected)

	authURL, err := m.BeginGoogleAuth(conn.ID, "https://frame.lan/api/auth/google/callback")
	require.NoError(t, err)
	u, err := url.Parse(authURL)
	require.NoError(t, err)
	state := u.Query().Get("state")
	require.NotEmpty(t, state)
	assert.Equal(t, "cid", u.Query().Get("client_id"))

	_, err = m.CompleteGoogleAuth("forged", "good")
	assert.ErrorIs(t, err, ErrUnknownOAuthState)

	id, err := m.CompleteGoogleAuth(state, "good")
	require.NoError(t, err)
	assert.Equal(t, conn.ID, id)
	_, err = m.CompleteGoogleAuth(state, "good")
	assert.ErrorIs(t, err, ErrUnknownOAuthState, "a state is used once")

	assert.Equal(t, "me@example.com", cal.Email())
	row, err := m.Store().Get(conn.ID)
	require.NoError(t, err)
	assert.Equal(t, "rt", row.GoogleState().RefreshToken)

	cals, err := cal.Calendars()
	require.NoError(t, err)
	require.Len(t, cals, 1)
	assert.Equal(t, "primary-id", cals[0].ID)

	events, err := cal.TodayEvents("", "UTC")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "Dinner", events[0].Summary)

	f.calendarStatus.Store(http.StatusForbidden)
	_, err = cal.Calendars()
	assert.ErrorIs(t, err, ErrCalendarNotAuthorized, "signed in without the calendar scope")
	f.calendarStatus.Store(http.StatusInternalServerError)
	_, err = cal.Calendars()
	assert.Error(t, err)
	assert.False(t, errors.Is(err, ErrCalendarNotAuthorized))

	require.NoError(t, m.GoogleLogout(conn.ID))
	_, err = cal.Calendars()
	assert.ErrorIs(t, err, ErrCalendarNotConnected)
}

func TestGoogleSignInSurvivesAFailedEmailLookup(t *testing.T) {
	f := newFakeGoogle(t)
	f.userinfoStatus.Store(http.StatusUnauthorized)
	db := setupGoogleDB(t)
	m := newGoogleManager(t, db, staticGoogleConfig{id: "cid", secret: "cs"})
	conn := mkConnection(t, db, model.SourceGooglePhotos, "Photos", struct{}{})

	authURL, err := m.BeginGoogleAuth(conn.ID, "http://x/cb")
	require.NoError(t, err)
	u, _ := url.Parse(authURL)
	_, err = m.CompleteGoogleAuth(u.Query().Get("state"), "bad")
	assert.Error(t, err, "a rejected code fails the sign-in")

	authURL, _ = m.BeginGoogleAuth(conn.ID, "http://x/cb")
	u, _ = url.Parse(authURL)
	_, err = m.CompleteGoogleAuth(u.Query().Get("state"), "good")
	require.NoError(t, err)
	row, _ := m.Store().Get(conn.ID)
	assert.True(t, row.GoogleState().Connected())
	assert.Empty(t, row.GoogleState().Email)
}

func TestBeginGoogleAuthNeedsAGoogleConnection(t *testing.T) {
	db := setupGoogleDB(t)
	m := newGoogleManager(t, db, staticGoogleConfig{id: "cid", secret: "cs"})
	immich := mkConnection(t, db, model.SourceImmich, "NAS", model.ImmichConfig{})
	_, err := m.BeginGoogleAuth(immich.ID, "http://x/cb")
	assert.Error(t, err)
	_, err = m.BeginGoogleAuth(999, "http://x/cb")
	assert.Error(t, err)
}

func TestGooglePhotosSourceServesAnImportedPhoto(t *testing.T) {
	db := setupGoogleDB(t)
	dataDir := t.TempDir()
	newGoogleManager(t, db, staticGoogleConfig{id: "cid", secret: "cs"})
	conn := mkConnection(t, db, model.SourceGooglePhotos, "Photos", struct{}{})
	path := filepath.Join(dataDir, "photos", "1_x.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, testJPEG(t, 50, 30), 0o644))
	img := model.Image{Source: model.SourceGooglePhotos, FilePath: path, ConnectionID: &conn.ID, Width: 50, Height: 30, Orientation: "landscape"}
	require.NoError(t, db.Create(&img).Error)

	src := NewGooglePhotosSource(db, dataDir)
	assert.Equal(t, model.SourceGooglePhotos, src.Name())
	dev := model.Device{Name: "F", Width: 50, Height: 30, Source: model.SourceGooglePhotos}
	require.NoError(t, db.Create(&dev).Error)
	resp, err := src.Fetch(&imagesource.Request{Device: &dev, Source: dev.Source, Width: 50, Height: 30, NativeWidth: 50, NativeHeight: 30})
	require.NoError(t, err)
	assert.Equal(t, []uint{img.ID}, resp.ImageIDs)
	assert.Equal(t, image.Rect(0, 0, 50, 30), resp.Image.Bounds())
}

func TestSettingsGoogleConfigsCarryTheirScopes(t *testing.T) {
	s := settingsWith(t, map[string]string{"google_client_id": "cid", "google_client_secret": "cs"})
	photos, err := s.GetGoogleConfig()
	require.NoError(t, err)
	assert.Equal(t, "cid", photos.ClientID)
	assert.Equal(t, "cs", photos.ClientSecret)
	assert.Contains(t, photos.Scopes, "https://www.googleapis.com/auth/photospicker.mediaitems.readonly")
	assert.NotContains(t, photos.Scopes, "https://www.googleapis.com/auth/calendar.readonly")

	cal, err := NewCalendarConfigProvider(s).GetGoogleConfig()
	require.NoError(t, err)
	assert.Equal(t, "cid", cal.ClientID)
	assert.Contains(t, cal.Scopes, "https://www.googleapis.com/auth/calendar.readonly")
	assert.NotContains(t, cal.Scopes, "https://www.googleapis.com/auth/photospicker.mediaitems.readonly")

	all, err := s.GetAll()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"google_client_id": "cid", "google_client_secret": "cs"}, all)

	var seen []string
	s.RegisterOnChange(func(k, v string) { seen = append(seen, k+"="+v) })
	require.NoError(t, s.Set("a", "1"))
	assert.Equal(t, []string{"a=1"}, seen)
}
