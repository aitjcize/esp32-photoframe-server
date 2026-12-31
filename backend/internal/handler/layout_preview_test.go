package handler

import (
	"net/http"
	"testing"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayoutPreview(t *testing.T) {
	needsChrome(t)
	a := newTestApp(t)
	type reply struct {
		HTML   string `json:"html"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	ask := func(settings map[string]any) reply {
		rec := a.admin(http.MethodPost, "/api/layout-preview", settings)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSON[reply](t, rec)
	}
	got := ask(map[string]any{
		"width": 800, "height": 480, "orientation": "portrait", "layout": "photo_info",
		"show_weather": true, "show_calendar": true, "max_calendar_events": 1,
	})
	assert.Equal(t, [2]int{480, 800}, [2]int{got.Width, got.Height}, "as it hangs")
	assert.Contains(t, got.HTML, "layout-photo_info portrait")
	assert.Contains(t, got.HTML, "21.5°C")
	assert.Contains(t, got.HTML, "Dentist")
	assert.NotContains(t, got.HTML, "Lunch with Ada", "the second event")
	assert.Contains(t, got.HTML, `src="data:image/jpeg;base64,"`, "where the page puts the photo")
	assert.NotContains(t, got.HTML, "<script")

	// A side panel with nothing in it is not made for a picture either
	plain := ask(map[string]any{"width": 800, "height": 480, "layout": "side_panel"})
	assert.NotContains(t, plain.HTML, `<div class="info-panel">`)
	assert.NotContains(t, plain.HTML, `class="overlay"`)
	assert.NotContains(t, plain.HTML, "21.5")

	// A whole photo has bars, and a blurred copy behind it under a layout
	fit := map[string]any{"width": 800, "height": 480, "display_mode": "fit", "background_color": "black"}
	whole := ask(fit)
	assert.Contains(t, whole.HTML, "background: black;")
	assert.NotContains(t, whole.HTML, `<img class="photo-blur"`)
	fit["show_date"] = true
	assert.Contains(t, ask(fit).HTML, `<img class="photo-blur"`)

	for _, bad := range []map[string]any{
		{"height": 480},
		{"width": 800, "height": 1 << 20},
		{"width": 800, "height": 480, "max_calendar_events": 1000},
	} {
		assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, "/api/layout-preview", bad).Code, bad)
	}
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/layout-preview", nil, "").Code)
}

func needsChrome(t *testing.T) {
	t.Helper()
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the painter")
	}
}
