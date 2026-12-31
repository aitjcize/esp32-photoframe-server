package homeassistant_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant/hatest"
)

func TestReads(t *testing.T) {
	home := hatest.New(t, map[string]string{
		"/api/config":                   `{"time_zone":"Asia/Taipei"}`,
		"/api/states":                   `[{"entity_id":"sun.sun","state":"up"}]`,
		"/api/states/sensor.kitchen":    `{"entity_id":"sensor.kitchen","state":"21.4","attributes":{"friendly_name":"Kitchen"}}`,
		"/api/history/period":           `[[{"state":"20","last_changed":"2026-12-30T10:00:00+00:00"},{"state":"21","last_changed":"2026-12-30T11:00:00+00:00"}]]`,
		"/api/calendars/calendar.home":  `[{"summary":"Dentist","start":{"dateTime":"2026-12-31T09:00:00+08:00"},"end":{"dateTime":"2026-12-31T10:00:00+08:00"}},{"summary":"New Year","start":{"date":"2027-01-01"},"end":{"date":"2027-01-02"}}]`,
		"/api/services/todo/get_items":  `{"service_response":{"todo.shop":{"items":[{"summary":"Milk","status":"needs_action","due":"2027-01-01"}]}}}`,
		"/api/camera_proxy/camera.door": "a picture",
		"/api/image_proxy/image.map":    "a map",
	})
	c, ctx := home.Client(), context.Background()

	zone, err := c.TimeZone(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Asia/Taipei", zone)

	all, err := c.States(ctx)
	require.NoError(t, err)
	assert.Equal(t, "sun.sun", all[0].Name(), "without a name")
	state, err := c.State(ctx, "sensor.kitchen")
	require.NoError(t, err)
	assert.Equal(t, "Kitchen", state.Name())

	to := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	past, err := c.History(ctx, "sensor.kitchen", to.AddDate(0, 0, -1), to)
	require.NoError(t, err)
	assert.Len(t, past, 2)
	last := home.Asked()[len(home.Asked())-1]
	assert.Contains(t, last, "GET /api/history/period/2026-12-30T09:00:00Z?")
	assert.Contains(t, last, "significant_changes_only=0")

	taipei, _ := time.LoadLocation("Asia/Taipei")
	events, err := c.Events(ctx, "calendar.home", to, to.AddDate(0, 0, 7))
	require.NoError(t, err)
	at, err := events[0].Start.In(time.UTC)
	require.NoError(t, err)
	assert.Equal(t, "2026-12-31T01:00:00Z", at.Format(time.RFC3339))
	at, err = events[1].Start.In(taipei)
	require.NoError(t, err)
	assert.Equal(t, "2027-01-01T00:00:00+08:00", at.Format(time.RFC3339), "a day begins where the frame is")

	left, err := c.Todos(ctx, "todo.shop")
	require.NoError(t, err)
	assert.Equal(t, "Milk", left[0].Summary)
	assert.Contains(t, home.Asked(), "POST /api/services/todo/get_items?return_response")
	_, err = c.Todos(ctx, "todo.other")
	assert.ErrorIs(t, err, homeassistant.ErrNotFound)

	for id, want := range map[string]string{"camera.door": "a picture", "image.map": "a map"} {
		got, err := c.Picture(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
	}
}

func TestTellsWhatIsWrong(t *testing.T) {
	home := hatest.New(t, map[string]string{"/api/states/sensor.a": "not JSON"})
	ctx := context.Background()
	_, err := home.Client().State(ctx, "sensor.b")
	assert.ErrorIs(t, err, homeassistant.ErrNotFound)
	_, err = home.Client().State(ctx, "sensor.a")
	assert.ErrorContains(t, err, "answer")
	_, err = (&homeassistant.Client{URL: home.Server.URL, Token: "wrong"}).State(ctx, "sensor.a")
	assert.ErrorIs(t, err, homeassistant.ErrToken)
	_, err = (&homeassistant.Client{URL: "homeassistant.local"}).States(ctx)
	assert.ErrorIs(t, err, homeassistant.ErrAddress)
	home.Down(true)
	_, err = home.Client().States(ctx)
	assert.ErrorContains(t, err, "502")
}

// An entity ID goes into an address: nothing else may
func TestOnlyAsksForEntities(t *testing.T) {
	home := hatest.New(t, nil)
	c, ctx, now := home.Client(), context.Background(), time.Now()
	for _, id := range []string{"", "kitchen", "../config", "sensor.a/../../config", "sensor.a?x=1", "Sensor.A", "sensor." + strings.Repeat("a", 300)} {
		_, err := c.State(ctx, id)
		assert.Error(t, err, id)
		_, err = c.History(ctx, id, now, now)
		assert.Error(t, err, id)
		_, err = c.Events(ctx, id, now, now)
		assert.Error(t, err, id)
		_, err = c.Todos(ctx, id)
		assert.Error(t, err, id)
		_, err = c.Picture(ctx, id)
		assert.Error(t, err, id)
	}
	assert.Empty(t, home.Asked())
}

func TestTokenIsNotSentElsewhere(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed a redirect") }))
	defer other.Close()
	home := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer home.Close()
	_, err := (&homeassistant.Client{URL: home.URL, Token: hatest.Token}).States(context.Background())
	assert.ErrorContains(t, err, "302")
}
