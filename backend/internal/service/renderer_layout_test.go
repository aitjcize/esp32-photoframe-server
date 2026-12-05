package service

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// The photo date is its own overlay option: every layout shows it whether or
// not today's date is shown, and with or without weather. (Photo + Info Strip
// and Side Panel used to show it only together with Show Date, leaving an
// empty strip when it was the only option on.)
func TestEveryLayoutShowsThePhotoDateOnItsOwn(t *testing.T) {
	s, err := NewRendererService()
	if err != nil {
		t.Fatal(err)
	}
	const photoDate = "Jul 04, 2019"
	const today = "Thu, Nov 19"
	for _, layout := range []string{"photo_info", "photo_overlay", "side_panel", ""} {
		for _, showDate := range []bool{false, true} {
			for _, showWeather := range []bool{false, true} {
				data := templateData{
					Layout: layout, Width: 800, Height: 480, BaseUnit: 4.8, PhotoRatio: 0.8,
					ShowDate: showDate, DateStr: today,
					ShowPhotoDate: true, PhotoDateStr: photoDate,
					ShowWeather: showWeather,
				}
				if showWeather {
					data.Weather = &weather.CurrentWeather{Temperature: 21.5, Humidity: 40}
				}
				var buf bytes.Buffer
				if err := s.tmpl.Execute(&buf, data); err != nil {
					t.Fatalf("layout %q: %v", layout, err)
				}
				html := buf.String()
				name := "layout=" + layout
				if showDate {
					name += " +date"
				}
				if showWeather {
					name += " +weather"
				}
				if !strings.Contains(html, photoDate) {
					t.Errorf("%s: photo date missing", name)
				}
				if got := strings.Contains(html, today); got != showDate {
					t.Errorf("%s: today's date shown = %v, want %v", name, got, showDate)
				}
			}
		}
	}
}

func overlayEvents(n int) []gcalendar.Event {
	evs := make([]gcalendar.Event, n)
	for i := range evs {
		evs[i] = gcalendar.Event{Summary: fmt.Sprintf("event-%d", i), Start: time.Now().Add(time.Duration(i) * time.Hour)}
	}
	return evs
}

// The overlay lists every event it is given; the event count caps them, not
// the template (which used to stop at three).
func TestOverlayListsEveryEvent(t *testing.T) {
	s, err := NewRendererService()
	require.NoError(t, err)
	evs := overlayEvents(8)
	var buf bytes.Buffer
	require.NoError(t, s.tmpl.Execute(&buf, templateData{
		Layout: model.LayoutPhotoOverlay, Width: 1600, Height: 1200, BaseUnit: 8,
		ShowCalendar: true, Events: evs, NextEvent: &evs[0],
	}))
	html := buf.String()
	for _, ev := range evs {
		assert.Equal(t, 1, strings.Count(html, ev.Summary+"\n"), ev.Summary)
	}
}

// Events that don't fit whole are dropped from the end, in every layout, so
// none is cut in half. Needs a local Chrome/Chromium.
func TestRenderDropsEventsThatDoNotFit(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the renderer")
	}
	s, err := NewRendererService()
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.ensureBrowser())

	evs := overlayEvents(10)
	for _, tc := range []struct {
		layout string
		w, h   int
	}{
		{model.LayoutPhotoOverlay, 400, 240},
		{model.LayoutPhotoInfo, 480, 800},
		{model.LayoutSidePanel, 480, 800},
	} {
		t.Run(tc.layout, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, s.tmpl.Execute(&buf, templateData{
				Layout: tc.layout, Width: tc.w, Height: tc.h, BaseUnit: 4.8, PhotoRatio: 0.8,
				IsPortrait: tc.h > tc.w, IsSmall: true, ShowDate: true, DateStr: "Sat, Dec 05",
				ShowCalendar: true, Events: evs, NextEvent: &evs[0],
			}))
			page, err := s.browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
			require.NoError(t, err)
			defer page.Close()
			require.NoError(t, page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: tc.w, Height: tc.h, DeviceScaleFactor: 1}))
			require.NoError(t, page.SetDocumentContent(buf.String()))
			page.MustWaitStable()
			_, err = page.Eval(dropOverflowingEventsJS)
			require.NoError(t, err)

			res, err := page.Eval(`() => {
			  const box = document.querySelector('.info-panel, .overlay').getBoundingClientRect();
			  const bottom = Math.min(box.bottom, window.innerHeight);
			  const shown = [...document.querySelectorAll('.event-item, .event-inline')]
			    .filter((el) => el.style.display !== 'none');
			  const cut = shown.filter((el) => {
			    const r = el.getBoundingClientRect();
			    const list = el.parentElement.getBoundingClientRect();
			    return r.top < 0 || r.bottom > bottom + 0.5 || (el.classList.contains('event-item') && r.bottom > list.bottom + 0.5);
			  });
			  return {shown: shown.length, cut: cut.length};
			}`)
			require.NoError(t, err)
			shown, cut := res.Value.Get("shown").Int(), res.Value.Get("cut").Int()
			assert.Equal(t, 0, cut, "events cut off")
			assert.GreaterOrEqual(t, shown, 1)
			assert.Less(t, shown, len(evs), "this panel has no room for all ten")
		})
	}
}
