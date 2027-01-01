package gcalendar

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeAPI(t *testing.T, h http.HandlerFunc) *http.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = old })
	return srv.Client()
}

func TestGetCalendarListDecodesEntries(t *testing.T) {
	hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/users/me/calendarList", r.URL.Path)
		w.Write([]byte(`{"items":[{"id":"me@x","summary":"Me","primary":true},{"id":"team@x","summary":"Team"}]}`))
	})
	cals, err := NewClient().GetCalendarList(hc)
	require.NoError(t, err)
	assert.Equal(t, []Calendar{{ID: "me@x", Summary: "Me", Primary: true}, {ID: "team@x", Summary: "Team"}}, cals)
}

func TestGetCalendarListStatusHandling(t *testing.T) {
	cases := []struct {
		status  int
		body    string
		wantErr string
	}{
		{http.StatusUnauthorized, "", ""},
		{http.StatusForbidden, "", ""},
		{http.StatusInternalServerError, "", "calendar list API returned status 500"},
		{http.StatusOK, "{", "failed to decode calendar list response"},
	}
	for _, tc := range cases {
		hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			w.Write([]byte(tc.body))
		})
		cals, err := NewClient().GetCalendarList(hc)
		assert.Nil(t, cals, "status %d", tc.status)
		if tc.wantErr == "" {
			assert.NoError(t, err, "status %d degrades to empty", tc.status)
		} else {
			assert.ErrorContains(t, err, tc.wantErr)
		}
	}
}

func TestGetCalendarListTransportError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = old })
	_, err := NewClient().GetCalendarList(http.DefaultClient)
	assert.ErrorContains(t, err, "calendar list API request failed")
	_, err = NewClient().GetTodayEvents(http.DefaultClient, "", "")
	assert.ErrorContains(t, err, "calendar API request failed")
}

type item struct {
	Summary string            `json:"summary"`
	Start   map[string]string `json:"start"`
	End     map[string]string `json:"end"`
}

func TestGetTodayEventsQueriesTodayAndFiltersPast(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	day := func(d time.Time) string { return d.Format("2006-01-02") }
	ts := func(d time.Time) string { return d.Format(time.RFC3339) }

	// Keep the ongoing event's start inside today so the expected ordering
	// holds even just after midnight.
	ongoingStart := now.Add(-time.Hour)
	if ongoingStart.Before(today) {
		ongoingStart = today.Add(time.Second)
	}
	items := []item{
		{"later", map[string]string{"dateTime": ts(now.Add(2 * time.Hour))}, map[string]string{"dateTime": ts(now.Add(3 * time.Hour))}},
		{"ended", map[string]string{"dateTime": ts(now.Add(-3 * time.Hour))}, map[string]string{"dateTime": ts(now.Add(-2 * time.Hour))}},
		{"ongoing", map[string]string{"dateTime": ts(ongoingStart)}, map[string]string{"dateTime": ts(now.Add(time.Hour))}},
		{"all day today", map[string]string{"date": day(today)}, map[string]string{"date": day(today.AddDate(0, 0, 1))}},
		{"all day yesterday", map[string]string{"date": day(today.AddDate(0, 0, -1))}, map[string]string{"date": day(today)}},
		{"multi-day spanning today", map[string]string{"date": day(today.AddDate(0, 0, -2))}, map[string]string{"date": day(today.AddDate(0, 0, 2))}},
	}

	var gotPath string
	var gotQuery map[string]string
	hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotQuery = map[string]string{}
		for k := range r.URL.Query() {
			gotQuery[k] = r.URL.Query().Get(k)
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	})

	events, err := NewClient().GetTodayEvents(hc, "team@group.calendar", "Asia/Taipei")
	require.NoError(t, err)

	assert.Equal(t, "/calendars/team@group.calendar/events", gotPath)
	assert.Equal(t, ts(today), gotQuery["timeMin"])
	assert.Equal(t, ts(today.Add(24*time.Hour)), gotQuery["timeMax"])
	assert.Equal(t, "true", gotQuery["singleEvents"])
	assert.Equal(t, "startTime", gotQuery["orderBy"])
	assert.Equal(t, "50", gotQuery["maxResults"], "room for the ten events a frame can show after ended ones")

	var names []string
	for _, ev := range events {
		names = append(names, ev.Summary)
	}
	// Sorted by start; ended timed events and yesterday's all-day event drop.
	assert.Equal(t, []string{"multi-day spanning today", "all day today", "ongoing", "later"}, names)
	assert.True(t, events[0].AllDay)
	assert.True(t, events[1].AllDay)
	assert.Equal(t, today, events[1].Start)
	assert.False(t, events[2].AllDay)
}

func TestGetTodayEventsDefaultsAndDegrades(t *testing.T) {
	t.Run("empty calendar id means primary", func(t *testing.T) {
		var gotPath string
		hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			w.Write([]byte(`{"items":[]}`))
		})
		events, err := NewClient().GetTodayEvents(hc, "", "Not/AZone")
		require.NoError(t, err)
		assert.Empty(t, events)
		assert.Equal(t, "/calendars/primary/events", gotPath)
	})
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
		events, err := NewClient().GetTodayEvents(hc, "primary", "")
		assert.NoError(t, err, "status %d is not an error", status)
		assert.Nil(t, events)
	}
	hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	_, err := NewClient().GetTodayEvents(hc, "primary", "")
	assert.EqualError(t, err, "calendar API returned status 502")

	hc = fakeAPI(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) })
	_, err = NewClient().GetTodayEvents(hc, "primary", "")
	assert.ErrorContains(t, err, "failed to decode calendar response")
}

func TestGetTodayEventsDropsUnparseableTimes(t *testing.T) {
	hc := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[{"summary":"garbled","start":{"dateTime":"yesterday-ish"},"end":{"dateTime":"nope"}},{"summary":"bad date","start":{"date":"2024-13-45"},"end":{"date":"x"}}]}`))
	})
	events, err := NewClient().GetTodayEvents(hc, "primary", "UTC")
	require.NoError(t, err)
	// Zero end times are never "after now", so both are filtered out.
	assert.Empty(t, events)
}

func TestGetNextEvent(t *testing.T) {
	now := time.Now()
	assert.Nil(t, GetNextEvent(nil))
	past := Event{Summary: "past", End: now.Add(-time.Minute)}
	allDay := Event{Summary: "allday", AllDay: true, End: now.Add(-time.Hour)}
	next := Event{Summary: "next", End: now.Add(time.Hour)}
	assert.Nil(t, GetNextEvent([]Event{past}))
	assert.Equal(t, "next", GetNextEvent([]Event{past, next, allDay}).Summary)
	assert.Equal(t, "allday", GetNextEvent([]Event{past, allDay, next}).Summary)
}

func TestFormatEventTime(t *testing.T) {
	assert.Equal(t, "All day", FormatEventTime(Event{AllDay: true, Start: time.Now()}))
	assert.Equal(t, "09:05", FormatEventTime(Event{Start: time.Date(2025, 1, 1, 9, 5, 0, 0, time.UTC)}))
	assert.Equal(t, "23:59", FormatEventTime(Event{Start: time.Date(2025, 1, 1, 23, 59, 0, 0, time.UTC)}))
}

// A calendar can be in another time zone than the frame.
func TestEventsAreInTheFramesTimeZone(t *testing.T) {
	zone, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	now := time.Now().In(zone)
	end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, zone)
	at := func(t time.Time) map[string]string {
		return map[string]string{"dateTime": t.UTC().Format(time.RFC3339)}
	}
	hc := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"items": []item{{"Call", at(end.Add(-time.Hour)), at(end)}}})
	})
	events, err := NewClient().GetTodayEvents(hc, "", "Asia/Taipei")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "22:59", FormatEventTime(events[0]))
	assert.Equal(t, "23:59", events[0].End.Format("15:04"))
}
