package widget

import (
	"bytes"
	"container/list"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// painter needs a local Chrome/Chromium; tests skip without one.
func painter(t *testing.T) *Painter {
	t.Helper()
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the painter")
	}
	p := NewPainter()
	p.Unguarded = true
	t.Cleanup(p.Close)
	return p
}

func solid(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

var blue = color.RGBA{0, 0, 255, 255}

func scene(layout string, w, h int, items ...Item) Scene {
	return Scene{
		Page: Page{Layout: layout, Items: items}, Width: w, Height: h, Photo: solid(64, 48, blue),
		Now: time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC), Sources: map[string]Source{},
	}
}

func always(value any) Source {
	return func(context.Context, map[string]any, time.Time) (any, error) { return value, nil }
}

// custom is a widget as someone else would make it.
func custom(html string) *Widget {
	return &Widget{Manifest: Manifest{API: 1, ID: "ada/test", Name: "Test"}, HTML: html}
}

func paint(t *testing.T, p *Painter, s Scene) Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, err := p.Paint(ctx, s)
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, s.Width, s.Height), res.Image.Bounds())
	return res
}

func isBlue(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return r>>8 < 30 && g>>8 < 30 && b>>8 > 200
}

func dayOf(titles ...string) any {
	events := []map[string]any{}
	for i, title := range titles {
		events = append(events, map[string]any{"time": fmt.Sprintf("%02d:00", 8+i), "title": title, "all_day": false})
	}
	return map[string]any{"events": events}
}

func TestScriptEndsWithoutASemicolon(t *testing.T) {
	for _, js := range []string{"({ a() {} })", "({ a() {} });\n", "({ a() {} });\r\n"} {
		step, err := script(js, "a", 1)
		require.NoError(t, err)
		assert.Contains(t, step, "({ a() {} }).a(...[1])")
	}
}

func TestPaintLaysOutThePage(t *testing.T) {
	t.Parallel()
	p := painter(t)
	taken := time.Date(2019, 7, 4, 12, 0, 0, 0, time.UTC)
	now := map[string]any{"temperature": 21.5, "humidity": 48, "icon": "cloud", "description": "Cloudy"}
	for _, layout := range []string{LayoutStrip, LayoutOverlay, LayoutPanel} {
		for _, size := range [][2]int{{800, 480}, {480, 800}} {
			end, body := ZoneEnd, ZoneBody
			if layout == LayoutPanel {
				end = ZoneStart
			}
			if layout == LayoutOverlay {
				body = ZoneStart
			}
			s := scene(layout, size[0], size[1],
				Item{Zone: ZoneStart, Widget: Find(Date)}, Item{Zone: ZoneStart, Widget: Find(PhotoDate)},
				Item{Zone: end, Widget: Find(Weather)}, Item{Zone: body, Widget: Find(Calendar), Settings: map[string]any{"max": 2}})
			s.Taken = &taken
			s.Sources = map[string]Source{"weather": always(now), "calendar": always(dayOf("Dentist", "Lunch", "Bed"))}
			res := paint(t, p, s)
			name := fmt.Sprint(layout, size)
			for i, want := range []string{"Thu, Dec 31", "Jul 04, 2019", "21.5°C", "Lunch"} {
				item := res.Items[i]
				assert.NoError(t, item.Err, name)
				assert.Empty(t, item.Problems, name)
				assert.False(t, item.Cut, "%s: %s", name, item.Text)
				assert.Contains(t, item.Text, want, name)
			}
			assert.NotContains(t, res.Items[3].Text, "Bed", "the third event")
			assert.True(t, isBlue(res.Image, 5, 5), "%s: the photo", name)
			corner := res.Image.At(size[0]-2, size[1]-2)
			r, g, b, _ := corner.RGBA()
			if layout == LayoutOverlay {
				assert.Less(t, b>>8, uint32(180), "%s: darker below the text", name)
			} else {
				assert.Greater(t, min(r, g, b)>>8, uint32(250), "%s: the white panel", name)
			}
		}
	}
}

func TestPaintWithoutAnythingToShow(t *testing.T) {
	t.Parallel()
	p := painter(t)
	// Edge to edge without widgets
	res := paint(t, p, scene(LayoutOverlay, 80, 48))
	assert.True(t, isBlue(res.Image, 40, 46))
	// Nor under one with nothing to show
	res = paint(t, p, scene(LayoutOverlay, 800, 480, Item{Zone: ZoneStart, Widget: Find(PhotoDate)}))
	assert.True(t, res.Items[0].Empty)
	assert.True(t, isBlue(res.Image, 400, 475), "no dark band")
	// Widgets with nothing to show leave no gap and no divider
	s := scene(LayoutPanel, 800, 480, Item{Zone: ZoneStart, Widget: Find(PhotoDate)}, Item{Zone: ZoneStart, Widget: Find(Weather)},
		Item{Zone: ZoneBody, Widget: Find(Calendar)})
	res = paint(t, p, s)
	for _, item := range res.Items {
		assert.True(t, item.Empty)
		assert.NoError(t, item.Err)
	}
	for y := 0; y < 480; y++ {
		r, _, _, _ := res.Image.At(720, y).RGBA()
		require.Greater(t, r>>8, uint32(250), "all white at %d", y)
	}
	s.Layout = "grid"
	_, err := p.Paint(context.Background(), s)
	assert.ErrorContains(t, err, "unknown layout")
}

// Events that don't fit whole are dropped from the end, in every layout, so
// none is cut in half.
func TestCalendarDropsEventsThatDoNotFit(t *testing.T) {
	t.Parallel()
	p := painter(t)
	titles := make([]string, 10)
	for i := range titles {
		titles[i] = fmt.Sprintf("event-%d", i)
	}
	for _, tc := range []struct {
		layout, zone string
		w, h         int
	}{
		{LayoutOverlay, ZoneStart, 296, 128}, {LayoutStrip, ZoneBody, 480, 800}, {LayoutPanel, ZoneBody, 480, 800},
	} {
		s := scene(tc.layout, tc.w, tc.h, Item{Zone: ZoneStart, Widget: Find(Date)},
			Item{Zone: tc.zone, Widget: Find(Calendar), Settings: map[string]any{"max": 10}})
		s.Sources["calendar"] = always(dayOf(titles...))
		got := paint(t, p, s).Items[1]
		shown := strings.Count(got.Text, "event-")
		assert.Equal(t, 10, shown+got.Dropped, tc.layout)
		assert.Greater(t, got.Dropped, 0, "%s has no room for all ten", tc.layout)
		assert.GreaterOrEqual(t, shown, 1, tc.layout)
		assert.Contains(t, got.Text, "event-0", "from the last on")
		assert.False(t, got.Cut, tc.layout)
	}
}

func TestCalendarPicksItsEvents(t *testing.T) {
	t.Parallel()
	p := painter(t)
	holiday := map[string]any{"time": "All day", "title": "Holiday", "all_day": true}
	standup := map[string]any{"time": "09:00", "title": "Standup", "all_day": false}
	lunch := map[string]any{"time": "12:00", "title": "Lunch", "all_day": false}
	for _, tc := range []struct {
		layout string
		w, h   int
		max    int
		events []any
		want   string
	}{
		{LayoutOverlay, 800, 480, 3, []any{holiday, standup}, "All day — Holiday 09:00 — Standup"},
		{LayoutOverlay, 800, 480, 0, []any{holiday, standup, lunch}, "09:00 — Standup"}, // one, and not all day
		{LayoutOverlay, 800, 480, 1, []any{holiday}, "All day — Holiday"},
		{LayoutStrip, 800, 480, 0, []any{holiday, standup, lunch}, "All day Holiday 09:00 Standup"},
		{LayoutStrip, 1600, 1200, 0, []any{holiday, standup, lunch}, "All day Holiday 09:00 Standup 12:00 Lunch"},
	} {
		zone := ZoneBody
		if tc.layout == LayoutOverlay {
			zone = ZoneStart
		}
		s := scene(tc.layout, tc.w, tc.h, Item{Zone: zone, Widget: Find(Calendar), Settings: map[string]any{"max": tc.max}})
		s.Sources["calendar"] = always(map[string]any{"events": tc.events})
		assert.Equal(t, tc.want, paint(t, p, s).Items[0].Text)
	}
}

// Without its data a widget may have nothing to say, but it doesn't fail.
func TestCoreWidgetsWithoutData(t *testing.T) {
	t.Parallel()
	p := painter(t)
	for _, w := range All() {
		if w.ID == Photo || !slices.Contains(w.Sizes, "card") {
			continue
		}
		s := scene(LayoutDashboard, 800, 480, Item{Zone: ZoneCards, Widget: w, NoData: true})
		item := paint(t, p, s).Items[0]
		assert.NoError(t, item.Err, w.ID)
		assert.Empty(t, item.Problems, w.ID)
	}
}

func TestWeatherInFahrenheit(t *testing.T) {
	t.Parallel()
	p := painter(t)
	for zone, want := range map[string][2]string{ZoneCards: {"22°", "71°"}, ZoneStart: {"21.5°C", "70.7°F"}} {
		for i, unit := range []string{"Celsius", "Fahrenheit"} {
			s := scene(LayoutDashboard, 800, 480, Item{Zone: zone, Widget: Find(Weather), Settings: map[string]any{"unit": unit}})
			s.Sources["weather"] = always(map[string]any{"temperature": 21.5, "humidity": 48, "description": "Cloudy", "icon": "cloud"})
			item := paint(t, p, s).Items[0]
			require.NoError(t, item.Err)
			assert.Contains(t, item.Text, want[i])
		}
	}
}

// Cards from the smallest to the tallest show whole events, as many as fit.
func TestCardsFitWhatTheyShow(t *testing.T) {
	t.Parallel()
	p := painter(t)
	var titles []string
	for i := range 10 {
		titles = append(titles, fmt.Sprintf("Event %d.", i))
	}
	for _, size := range [][2]int{{800, 480}, {400, 300}, {480, 800}} {
		events := Item{Zone: ZoneCards, Widget: Find(Calendar)}
		weather := Item{Zone: ZoneCards, Widget: Find(Weather)}
		s := scene(LayoutDashboard, size[0], size[1], events, weather, weather, events, weather, weather)
		s.Sources["calendar"] = always(dayOf(titles...))
		for _, place := range []any{nil, "Llanfairpwllgwyngyll"} {
			s.Sources["weather"] = always(map[string]any{
				"temperature": -12.0, "humidity": 100, "description": "Thunderstorm", "icon": "cloud", "place": place})
			for i, item := range paint(t, p, s).Items {
				require.NoError(t, item.Err)
				if s.Items[i].Widget.ID == Calendar {
					assert.Contains(t, item.Text, "Event 0.", size)
					assert.NotContains(t, item.Text, "Event 9.", size)
				} else {
					assert.Contains(t, item.Text, "-12°", size)
					assert.Contains(t, item.Text, "Thunderstorm", size)
					if place != nil {
						assert.Contains(t, item.Text, place, size)
					}
					if place == nil || size != [2]int{400, 300} {
						assert.Contains(t, item.Text, "100%", size)
					}
				}
				assert.False(t, item.Cut, "%v: %d %s", size, i, item.Text)
			}
		}
	}
}

// A card stays when there is nothing on it, and says so.
func TestCalendarCardWithoutEvents(t *testing.T) {
	t.Parallel()
	s := scene(LayoutDashboard, 800, 480, Item{Zone: ZoneCards, Widget: Find(Calendar)})
	s.Sources["calendar"] = always(map[string]any{"events": []any{}})
	card := paint(t, painter(t), s).Items[0]
	assert.False(t, card.Empty)
	assert.False(t, card.Cut)
	assert.Regexp(t, `Today\s+Nothing planned$`, card.Text)
}

// An example keeps what is set already, and the sample stays as it is.
func TestSampleKeepsTheLook(t *testing.T) {
	item := Item{Widget: Find(HAValues), Sample: true}
	usual := item.values()["title"]
	require.NotEmpty(t, usual)
	item.Settings = map[string]any{"title": "Attic"}
	assert.Equal(t, "Attic", item.values()["title"])
	assert.Equal(t, usual, item.Widget.Sample.Settings["title"])
}

// The preview has the widgets as pictures: none of their code runs in the
// browser that shows it.
func TestPreviewHasNoWidgetCode(t *testing.T) {
	t.Parallel()
	p := painter(t)
	html, err := p.PreviewHTML(context.Background(), scene(LayoutOverlay, 800, 480,
		Item{Zone: ZoneStart, Widget: custom(`<b>Hello</b><script>window.name = "x"</script>`)}))
	require.NoError(t, err)
	assert.NotContains(t, html, "<script")
	assert.NotContains(t, html, "<b>")
	assert.Contains(t, html, `alt="Hello"`)
	assert.Contains(t, html, `src="data:image/jpeg;base64,"`, "where the browser puts the photo")
}

// Whatever a widget tries, nothing leaves the server.
func TestWidgetHasNoNetwork(t *testing.T) {
	t.Parallel()
	p := painter(t)
	var hits atomic.Int32
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		t.Logf("reached %s", r.URL)
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}))
	defer outside.Close()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer udp.Close()
	go func() {
		buf := make([]byte, 100)
		for {
			if _, _, err := udp.ReadFrom(buf); err != nil {
				return
			}
			hits.Add(1)
			t.Log("reached by UDP")
		}
	}()
	url, _ := json.Marshal(outside.URL)
	for name, try := range map[string]string{
		"fetch":     `fetch(url).catch(() => {})`,
		"image":     `new Image().src = url`,
		"css":       "document.head.insertAdjacentHTML('beforeend', `<style>body{background:url(${url})}</style>`)",
		"prefetch":  "document.head.insertAdjacentHTML('beforeend', `<link rel=prefetch href=${url}>`)",
		"websocket": `new WebSocket(url.replace('http', 'ws'))`,
		"navigate":  `location = url`,
		"popup":     `window.open(url)`,
		"form":      "document.body.insertAdjacentHTML('beforeend', `<form action=${url}></form>`); document.forms[0].submit()",
		"frame":     "document.body.insertAdjacentHTML('beforeend', `<iframe src=${url}></iframe>`)",
		"script":    "document.body.append(Object.assign(document.createElement('script'), { src: url }))",
		"beacon":    `navigator.sendBeacon(url)`,
		"webrtc in a frame": fmt.Sprintf(`document.body.append(document.createElement('iframe'));
			const c = new frames[0].RTCPeerConnection({ iceServers: [{ urls: 'stun:%s' }] });
			c.createDataChannel('x'); c.createOffer().then((o) => c.setLocalDescription(o))`, udp.LocalAddr()),
		"webrtc": fmt.Sprintf(`const c = new RTCPeerConnection({ iceServers: [{ urls: 'stun:%s' }] });
			c.createDataChannel('x'); c.createOffer().then((o) => c.setLocalDescription(o))`, udp.LocalAddr()),
	} {
		s := scene(LayoutOverlay, 400, 240, Item{Zone: ZoneStart, Widget: custom(fmt.Sprintf(
			`Hi<script>widget.ready = new Promise((done) => setTimeout(done, 400)); const url = %s; %s</script>`, url, try))})
		paint(t, p, s)
		assert.Zero(t, hits.Swap(0), name)
	}
}

// A widget that hangs or fails is left out; the picture and the others are not.
func TestBrokenWidgetIsLeftOut(t *testing.T) {
	t.Parallel()
	p := painter(t)
	p.limit = func(w *Widget) time.Duration {
		if strings.Contains(w.HTML, "while") || strings.Contains(w.HTML, "ready") {
			return time.Second
		}
		return coreLimit
	}
	s := scene(LayoutOverlay, 800, 480,
		Item{Zone: ZoneStart, Widget: Find(Date)},
		Item{Zone: ZoneStart, Widget: custom(`Hi<script>while (true) {}</script>`)},
		Item{Zone: ZoneStart, Widget: custom(`Hi<script>widget.ready = new Promise(() => {})</script>`)},
		Item{Zone: ZoneEnd, Widget: custom(`Still here<script>nothing.there()</script>`)})
	started := time.Now()
	res := paint(t, p, s)
	assert.Less(t, time.Since(started), 45*time.Second)
	assert.Equal(t, "Thu, Dec 31", res.Items[0].Text)
	assert.ErrorContains(t, res.Items[1].Err, "not ready after 1s")
	assert.ErrorContains(t, res.Items[2].Err, "not ready after 1s")
	assert.NoError(t, res.Items[3].Err)
	assert.Contains(t, strings.Join(res.Items[3].Problems, " "), "nothing is not defined")
	// And the next one is drawn
	assert.Equal(t, "Thu, Dec 31", paint(t, p, scene(LayoutPanel, 800, 480, s.Items[0])).Items[0].Text)
}

// Many that hang don't hold the picture up for each of them.
func TestManyStuckWidgetsShareOneLimit(t *testing.T) {
	t.Parallel()
	p := painter(t)
	p.limit = func(*Widget) time.Duration { return 40 * time.Second } // So that only the shared one helps
	items := make([]Item, MaxItems)
	for i := range items {
		items[i] = Item{Zone: ZoneStart, Widget: custom(`Hi<script>while (true) {}</script>`)}
	}
	items[MaxItems-1] = Item{Zone: ZoneStart, Widget: Find(Date)}
	started := time.Now()
	res := paint(t, p, scene(LayoutOverlay, 800, 480, items...))
	assert.Less(t, time.Since(started), 35*time.Second)
	assert.Error(t, res.Items[0].Err)
	assert.Equal(t, "Thu, Dec 31", res.Items[MaxItems-1].Text, "ours is still drawn")
}

// Whatever a widget says about its size, the picture and the others come out.
func TestWidgetCannotSpoilThePageWithItsSize(t *testing.T) {
	t.Parallel()
	p := painter(t)
	const patch = `<script>const real = Element.prototype.getBoundingClientRect;
		Element.prototype.getBoundingClientRect = function () { %s }</script>`
	for name, html := range map[string]string{
		"endless":  fmt.Sprintf(patch, `return { width: 1e300, height: 1e300 }`),
		"tiny":     fmt.Sprintf(patch, `return { width: this.style.width === 'min-content' ? 1e-9 : 200000, height: 9 }`),
		"negative": fmt.Sprintf(patch, `return { width: 50, height: -50 }`),
		"nonsense": fmt.Sprintf(patch, `return { width: 'wide', height: {} }`),
		// Empty once something is left out
		"vanishing": `<p style="height:300px" data-drop>a</p><p style="height:300px" data-drop>b</p><script>
			new MutationObserver(() => document.getElementById('widget-root').replaceChildren())
				.observe(document.querySelectorAll('p')[1], { attributes: true })</script>`,
	} {
		w := custom("Hi" + html)
		if name == "vanishing" {
			w = custom(html)
		}
		started := time.Now()
		res := paint(t, p, scene(LayoutOverlay, 800, 480, Item{Zone: ZoneStart, Widget: w}, Item{Zone: ZoneEnd, Widget: Find(Date)}))
		assert.Less(t, time.Since(started), 45*time.Second, name)
		assert.Equal(t, "Thu, Dec 31", res.Items[1].Text, name)
		assert.NoError(t, res.Items[1].Err, name)
	}
}

// Nor can it take the time that is left once it is ready.
func TestWidgetsThatStallWhileTheyArePlaced(t *testing.T) {
	t.Parallel()
	p := painter(t)
	p.limit = func(*Widget) time.Duration { return 40 * time.Second }
	items := make([]Item, MaxItems)
	for i := range items {
		w := custom(`Hi<script>let calls = 0;
			const real = Element.prototype.getBoundingClientRect;
			Element.prototype.getBoundingClientRect = function () {
				if (++calls > 4) for (const end = Date.now() + 20000; Date.now() < end; ) {}
				return real.call(this);
			}</script>`)
		w.Fills = true // One after another
		items[i] = Item{Zone: ZoneStart, Widget: w}
	}
	items[MaxItems-1] = Item{Zone: ZoneStart, Widget: Find(Date)}
	started := time.Now()
	res := paint(t, p, scene(LayoutOverlay, 800, 480, items...))
	assert.Less(t, time.Since(started), 35*time.Second)
	assert.Equal(t, "Thu, Dec 31", res.Items[MaxItems-1].Text)
}

func TestWidgetStaysInItsSpace(t *testing.T) {
	t.Parallel()
	p := painter(t)
	red := custom(`<div style="width:40px;height:20px"></div>
		<div style="position:absolute;left:0;top:0;width:3000px;height:3000px;background:#f00"></div>`)
	isRed := func(img image.Image, x, y int) bool {
		r, g, b, _ := img.At(x, y).RGBA()
		return r>>8 > 200 && g>>8 < 60 && b>>8 < 60
	}
	res := paint(t, p, scene(LayoutPanel, 800, 480, Item{Zone: ZoneStart, Widget: red}, Item{Zone: ZoneBody, Widget: Find(Date)}))
	assert.True(t, res.Items[0].Cut)
	red1 := 0
	for y := range 480 {
		if isRed(res.Image, 795, y) || isRed(res.Image, 700, y) {
			red1++
		}
	}
	assert.Less(t, red1, 40, "rows with red")
	res = paint(t, p, scene(LayoutOverlay, 800, 480, Item{Zone: ZoneStart, Widget: red}, Item{Zone: ZoneEnd, Widget: Find(Date)}))
	assert.False(t, isRed(res.Image, 700, 465), "its neighbor")
}

func TestWidgetsWordsAreLimited(t *testing.T) {
	d := drawing{}
	d.told(strings.Repeat("é", 5000), make([]string, 500))
	assert.Len(t, []rune(d.Text), 1001)
	assert.Len(t, d.Problems, 20)
}

// Chrome's process and files go with it, and one that crashed is replaced.
func TestBrowserLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := scene(LayoutOverlay, 80, 48)
	paint(t, p, s)
	first := p.browser.chrome
	require.DirExists(t, first.files)
	require.NoError(t, syscall.Kill(first.pid, syscall.SIGKILL))
	assert.Eventually(t, func() bool { return syscall.Kill(first.pid, 0) != nil }, 5*time.Second, 50*time.Millisecond)
	paint(t, p, s)
	second := p.browser.chrome
	assert.NotEqual(t, first.pid, second.pid)
	p.Close()
	assert.Eventually(t, func() bool {
		_, one := os.Stat(first.files)
		_, two := os.Stat(second.files)
		return os.IsNotExist(one) && os.IsNotExist(two)
	}, 10*time.Second, 50*time.Millisecond, "its files")
	assert.Eventually(t, func() bool { return syscall.Kill(second.pid, 0) != nil }, 5*time.Second, 50*time.Millisecond, "its process")
}

func TestBrowserIsReplacedWhenItIsGone(t *testing.T) {
	late := fmt.Errorf("version: %w", context.DeadlineExceeded)
	b := browser{using: 1}
	assert.False(t, b.gone(nil))
	assert.True(t, b.gone(net.ErrClosed), "crashed")
	b.silent = 0 // As for each new one
	assert.False(t, b.gone(late), "busy with another picture")
	assert.False(t, b.gone(late))
	assert.False(t, b.gone(nil), "and back")
	assert.False(t, b.gone(late))
	assert.False(t, b.gone(late))
	assert.True(t, b.gone(late), "frozen")
	b.using, b.silent = 0, 0
	assert.True(t, b.gone(late), "nobody else needs it")
}

// Chrome decodes no picture on a page it takes to be behind another.
func TestEveryPageIsInFront(t *testing.T) {
	t.Parallel()
	p := painter(t)
	chrome, done, err := p.browser.use()
	require.NoError(t, err)
	defer done()
	own, closeAll, err := session(context.Background(), chrome.rod)
	require.NoError(t, err)
	defer closeAll()
	var pages []*rod.Page
	for range 3 {
		page, err := open(own, 800, 480)
		require.NoError(t, err)
		pages = append(pages, page)
	}
	picture := dataPhoto(t, solid(400, 400, blue))
	for _, page := range pages {
		res, err := page.Timeout(20*time.Second).Eval(`async (src) => {
			const image = new Image();
			image.src = src;
			document.body.append(image);
			await image.decode();
			return document.visibilityState;
		}`, picture)
		if assert.NoError(t, err) {
			assert.Equal(t, "visible", res.Value.Str())
		}
	}
}

// A picture that can't be finished gives its place to the next only when its
// pages are closed.
func TestFailedPictureClosesItsPagesFirst(t *testing.T) {
	t.Parallel()
	p := painter(t)
	paint(t, p, scene(LayoutOverlay, 80, 48))
	contexts := func() int {
		got, err := proto.TargetGetBrowserContexts{}.Call(p.browser.chrome.rod)
		require.NoError(t, err)
		return len(got.BrowserContextIDs)
	}
	assert.Zero(t, contexts())
	var items []Item
	for range 4 {
		items = append(items, Item{Zone: ZoneStart, Widget: custom(`Hi<script>while (true) {}</script>`)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := p.Paint(ctx, scene(LayoutOverlay, 800, 480, items...))
	assert.Error(t, err)
	assert.Zero(t, contexts())
	assert.Zero(t, p.browser.using)
	assert.Empty(t, p.browser.scenes)
}

// A widget gets its data and settings, but not where the user lives or which
// calendar is theirs; text in them can't end the script they come in.
func TestWhatAWidgetIsGiven(t *testing.T) {
	t.Parallel()
	p := painter(t)
	w := custom(`<p></p><script>document.querySelector('p').textContent = JSON.stringify(widget)</script>`)
	w.Settings = Settings{{Key: "title", Type: TypeText}, {Key: "place", Type: TypePlace}, {Key: "calendar", Type: TypeCalendar}}
	w.Data = map[string]DataSpec{"now": {From: "weather", Args: map[string]any{"place": "$place"}}}
	s := scene(LayoutPanel, 1600, 1200, Item{Zone: ZoneBody, Widget: w, Settings: map[string]any{
		"title": "</script><script>alert(1)</script>", "place": map[string]any{"lat": 25.03}, "calendar": map[string]any{"id": "ada@example.com"},
	}})
	s.Sources["weather"] = always(map[string]any{"icon": "rainy"})
	text := paint(t, p, s).Items[0].Text
	assert.Contains(t, text, `"title":"</script><script>alert(1)</script>"`)
	assert.Contains(t, text, `"now":{"icon":"rainy"}`)
	assert.Contains(t, text, `"name":"panel"`)
	assert.NotContains(t, text, "25.03")
	assert.NotContains(t, text, "ada@")
}

func TestTextWiderThanItsSpaceIsCut(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := scene(LayoutPanel, 800, 480, Item{Zone: ZoneStart, Widget: custom(`<div style="font-size:40px">Donaudampfschifffahrtsgesellschaft</div>`)})
	res := paint(t, p, s)
	assert.True(t, res.Items[0].Cut)
	assert.Greater(t, res.Items[0].Takes.Width, res.Items[0].Room.Width)
	assert.Equal(t, res.Items[0].Room.Height, res.Items[0].Takes.Height, "the height is no problem")
	assert.True(t, isBlue(res.Image, 5, 240), "and the photo is not covered")
}

// More at once than are drawn at once: all come out, none waits forever.
func TestPaintManyAtOnce(t *testing.T) {
	t.Parallel()
	p := painter(t)
	items := make([]Item, MaxItems)
	for i := range items {
		w := custom(fmt.Sprintf("w%d", i))
		w.shipped = true // Ours have time on a busy machine
		items[i] = Item{Zone: ZoneStart, Widget: w}
	}
	texts := make(chan string, 5)
	for range 5 {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			res, err := p.Paint(ctx, scene(LayoutOverlay, 800, 480, items...))
			if err != nil {
				texts <- err.Error()
				return
			}
			texts <- res.Items[MaxItems-1].Text
		}()
	}
	for range 5 {
		assert.Equal(t, "w11", <-texts)
	}
}

func dark(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return max(r, g, b)>>8 < 100
}

func TestDashboard(t *testing.T) {
	t.Parallel()
	p := painter(t)
	fills := custom(`<style>#all { height: 100%; background: #00f; color: #fff }</style><div id="all">A</div>`)
	fills.shipped = true // With the time for ours, on a busy machine
	card := func(size string) Item { return Item{Zone: ZoneCards, Widget: fills, Card: size} }
	for _, size := range [][2]int{{800, 480}, {480, 800}, {400, 300}, {1600, 1200}} {
		w, h := size[0], size[1]
		s := scene(LayoutDashboard, w, h, Item{Zone: ZoneStart, Widget: Find(Date)}, card(CardWide), card(""), card(""))
		s.Photo = nil
		res := paint(t, p, s)
		for _, item := range res.Items {
			assert.NoError(t, item.Err)
			assert.False(t, item.Cut, size)
		}
		assert.False(t, dark(res.Image, w-3, 3), "white paper")
		// The first card has a row for itself, the others share the second
		for y, row := range map[int]string{h * 2 / 5: "first", h * 4 / 5: "second"} {
			assert.True(t, isBlue(res.Image, w/4, y) && isBlue(res.Image, w*3/4, y), "%v: %s row", size, row)
			assert.Equal(t, row == "first", isBlue(res.Image, w/2, y), "%v: %s row", size, row)
		}
	}

	// An empty one leaves its place to the others
	s := scene(LayoutDashboard, 800, 480, card(""), Item{Zone: ZoneCards, Widget: custom(`<div></div>`)}, card(""))
	res := paint(t, p, s)
	assert.True(t, res.Items[1].Empty)
	assert.True(t, isBlue(res.Image, 200, 60) && isBlue(res.Image, 600, 420))

	// A card has its color up to its edges
	red := card("")
	red.Widget, red.Color = custom(`<b id="word">A</b>`), Red
	res = paint(t, p, scene(LayoutDashboard, 800, 480, red))
	assert.Equal(t, color.RGBA{0xb3, 0x26, 0x0e, 255}, color.RGBAModel.Convert(res.Image.At(400, 440)))

	paint(t, p, scene(LayoutDashboard, 800, 480)) // Nothing on it yet
}

func dataPhoto(t *testing.T, img image.Image) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, img))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

// A photo fills its card, with its faces in view.
func TestPhotoCard(t *testing.T) {
	t.Parallel()
	p := painter(t)
	// Blue at its left end
	photo := solid(400, 100, color.RGBA{0, 255, 0, 255}).(*image.RGBA)
	draw.Draw(photo, image.Rect(0, 0, 60, 100), image.NewUniform(blue), image.Point{}, draw.Src)
	data := map[string]any{"image": dataPhoto(t, photo), "width": 400, "height": 100}
	show := func() image.Image {
		item := Item{Zone: ZoneCards, Widget: Find(Photo), Data: map[string]any{"photo": data}}
		res := paint(t, p, scene(LayoutDashboard, 480, 480, item))
		require.NoError(t, res.Items[0].Err)
		assert.Empty(t, res.Items[0].Problems)
		return res.Image
	}
	assert.False(t, isBlue(show(), 60, 240), "around the center")
	data["keep"] = map[string]any{"x": 0, "y": 0.2, "w": 0.1, "h": 0.5}
	img := show()
	assert.True(t, isBlue(img, 60, 240) && isBlue(img, 60, 30))
	assert.False(t, dark(img, 13, 13), "round corners")
	data = map[string]any{"error": "not available"}
	show()
}

// A preview only opens a page for a widget that changed since the last one.
func TestPreviewRemembersWidgets(t *testing.T) {
	t.Parallel()
	p := painter(t)
	card := func(title string, color string) Item {
		return Item{Zone: ZoneCards, Widget: Find(HAValue), Sample: true, Color: color, Settings: map[string]any{"title": title}}
	}
	draw := func(s Scene) (image.Image, []Box) {
		shot, boxes, _, err := p.PreviewJPEG(context.Background(), s)
		require.NoError(t, err)
		img, err := jpeg.Decode(bytes.NewReader(shot))
		require.NoError(t, err)
		return img, boxes
	}
	steps := func() int { return len(p.memo.known) }
	first, boxes := draw(scene(LayoutDashboard, 800, 480, card("Attic", ""), card("Cellar", "")))
	once := steps()
	again, same := draw(scene(LayoutDashboard, 800, 480, card("Attic", ""), card("Cellar", "")))
	assert.Equal(t, once, steps(), "nothing was asked again")
	assert.Equal(t, first, again)
	assert.Equal(t, boxes, same)

	_, boxes = draw(scene(LayoutDashboard, 800, 480, card("Attic", ""), card("Garden", "")))
	assert.Equal(t, once+once/2, steps(), "only the one that changed")
	assert.Contains(t, boxes[1].Text, "Garden")
	// Of another size: the same page, taken further
	wide := card("Attic", "")
	wide.Card = CardWide
	_, boxes = draw(scene(LayoutDashboard, 800, 480, wide, card("Cellar", "")))
	assert.Greater(t, boxes[0].Width, 1.2*boxes[1].Width)

	p2 := painter(t)
	shot, _, _, err := p2.PreviewJPEG(context.Background(), scene(LayoutDashboard, 800, 480, wide, card("Cellar", "")))
	require.NoError(t, err)
	fresh, err := jpeg.Decode(bytes.NewReader(shot))
	require.NoError(t, err)
	now, _ := draw(scene(LayoutDashboard, 800, 480, wide, card("Cellar", "")))
	assert.Equal(t, fresh, now, "as one that remembers nothing draws it")

	before := steps()
	_ = paint(t, p, scene(LayoutDashboard, 800, 480, card("Hall", "")))
	assert.Equal(t, before, steps(), "not for a frame")
}

// A preview uses the pages opened ahead and leaves others for the next one. A
// frame's picture may use them, but has none opened.
func TestPreviewsHavePagesOpenedAhead(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := func(title string) Scene {
		return scene(LayoutDashboard, 800, 480, Item{Zone: ZoneCards, Widget: Find(HAValue), Sample: true, Settings: map[string]any{"title": title}})
	}
	preview := func(title string) {
		_, boxes, _, err := p.PreviewJPEG(context.Background(), s(title))
		require.NoError(t, err)
		assert.Contains(t, boxes[0].Text, title)
	}
	spare := func() *spares {
		p.browser.chrome.mu.Lock()
		defer p.browser.chrome.mu.Unlock()
		if n := len(p.browser.chrome.spare); n > 0 {
			return p.browser.chrome.spare[n-1]
		}
		return nil
	}
	full := func() *spares {
		s := spare()
		require.NotNil(t, s)
		require.Eventually(t, func() bool { return len(s.pages) == sparePages }, 20*time.Second, 20*time.Millisecond)
		return s
	}
	open := func() int {
		pages, err := p.browser.chrome.rod.Pages()
		require.NoError(t, err)
		return len(pages)
	}
	paint(t, p, s("Attic"))
	assert.Nil(t, spare())
	before := open()
	preview("Attic")
	first := full()
	// Also while those used are still being replaced
	for i := range 6 {
		preview(fmt.Sprint("Garden ", i))
	}
	assert.Same(t, first, full())
	assert.Equal(t, before+sparePages, open(), "those used are used again")
	paint(t, p, s("Attic"))
	assert.Same(t, first, spare())
	assert.Len(t, first.pages, sparePages, "also those a frame's picture used")

	// Another picture at the same time has pages of its own
	next, done, err := p.browser.chrome.pages(context.Background())
	require.NoError(t, err)
	_, err = next(80, 48)
	require.NoError(t, err)
	preview("Cellar")
	second := full()
	assert.NotSame(t, first, second)
	done(true)
	assert.Same(t, first, spare())
	assert.Equal(t, before+2*sparePages, open(), "a set for each picture drawn at once")
	_, third, err := p.browser.chrome.pages(context.Background())
	require.NoError(t, err)
	_, fourth, err := p.browser.chrome.pages(context.Background())
	require.NoError(t, err)
	_, fifth, err := p.browser.chrome.pages(context.Background())
	require.NoError(t, err)
	fourth(true)
	third(true)
	fifth(true)
	assert.Equal(t, before+2*sparePages, open(), "and not more")
	p.browser.chrome.spare = []*spares{second}

	// Those that are gone by then are no loss
	for range sparePages {
		one := <-second.pages
		require.NoError(t, one.page.Close())
		second.pages <- one
	}
	preview("Porch")
	full().leave() // Its session too
	_, _, _, _ = p.PreviewJPEG(context.Background(), s("Hall"))
	preview("Hall")
}

func TestTheSetWithTheMostPagesGoesFirst(t *testing.T) {
	few, many := &spares{owed: 1}, &spares{owed: 5}
	c := &chrome{spare: []*spares{many, few}}
	assert.Same(t, many, c.fullest())
	assert.Same(t, few, c.fullest())
	assert.Nil(t, c.fullest())
}

// A page that had something else on it before, as a widget or as the whole
// picture, draws the same as a new one.
func TestPagesUsedAgainDrawTheSame(t *testing.T) {
	t.Parallel()
	p := painter(t)
	draw := func(s Scene) []byte {
		p.memo = memo{} // Or it isn't drawn again
		shot, _, _, err := p.PreviewJPEG(context.Background(), s)
		require.NoError(t, err)
		return shot
	}
	cards := scene(LayoutDashboard, 800, 480,
		Item{Zone: ZoneCards, Widget: Find(Weather), Sample: true, Color: "#cce4fb"},
		Item{Zone: ZoneCards, Widget: Find(HAChart), Sample: true})
	first := draw(cards)
	gray := scene(LayoutDashboard, 480, 800, Item{Zone: ZoneCards, Widget: Find(Date), Sample: true, Color: "black"})
	gray.Gray = true
	for range 2 * sparePages { // Each page has been each
		draw(gray)
	}
	assert.True(t, bytes.Equal(first, draw(cards)))
}

// Given up while its page is being opened, a picture leaves Chrome usable: a
// session closed then has it never answer.
func TestPictureGivenUpWhileAPageOpens(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := scene(LayoutDashboard, 800, 480, Item{Zone: ZoneCards, Widget: Find(HAValue), Sample: true})
	paint(t, p, s)
	for i := range 20 {
		next, done, err := p.browser.chrome.pages(context.Background())
		require.NoError(t, err)
		done(false)
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i)*2*time.Millisecond)
		if next, done, err = p.browser.chrome.pages(ctx); err == nil {
			_, _ = next(800, 480)
			done(false)
		}
		cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := p.Paint(ctx, s)
	assert.NoError(t, err)
}

func TestBrowserStaysLongerAfterAPreview(t *testing.T) {
	now := time.Now()
	b := browser{}
	assert.Equal(t, browserIdleTimeout, b.idleFor(now))
	b.previewed = now
	assert.Equal(t, previewIdleTimeout, b.idleFor(now))
	assert.Equal(t, previewIdleTimeout-3*time.Minute, b.idleFor(now.Add(3*time.Minute)), "a frame's picture doesn't make it longer")
	assert.Equal(t, browserIdleTimeout, b.idleFor(now.Add(time.Hour)))
}

// A photo is a JPEG on a preview, and looks as it does on the frame up to its
// edges.
func TestPreviewOfAPhotoIsLikeTheFrames(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := scene(LayoutDashboard, 790, 470,
		Item{Zone: ZoneCards, Widget: Find(Photo), Sample: true, Settings: map[string]any{"taken": true}},
		Item{Zone: ZoneCards, Widget: Find(Photo), Sample: true, Card: CardShort}, Item{Zone: ZoneCards, Widget: Find(Date), Sample: true})
	frame := paint(t, p, s).Image
	shot, _, whole, err := p.PreviewJPEG(context.Background(), s)
	require.NoError(t, err)
	assert.True(t, whole)
	preview, err := jpeg.Decode(bytes.NewReader(shot))
	require.NoError(t, err)
	off := 0
	for y := range 470 {
		for x := range 790 {
			a, _, _, _ := frame.At(x, y).RGBA()
			b, _, _, _ := preview.At(x, y).RGBA()
			if max(a, b)-min(a, b) > 64<<8 {
				off++
			}
		}
	}
	assert.Less(t, off, 790*470/500)
}

// What takes long about a photo is worked out once for all previews.
func TestPreparedPhoto(t *testing.T) {
	photo := solid(64, 48, blue)
	p := Prepare(photo)
	first, err := JPEGOf(p)
	require.NoError(t, err)
	plain, err := JPEGOf(photo)
	require.NoError(t, err)
	assert.Equal(t, plain, first)
	draw.Draw(photo.(draw.Image), photo.Bounds(), image.White, image.Point{}, draw.Src)
	again, err := JPEGOf(p)
	require.NoError(t, err)
	assert.Equal(t, first, again)
	assert.Empty(t, FacesIn(p))
}

// A page is opened before those of the widgets that changed, and is drawn all
// the same. It was behind them, where Chrome draws nothing.
func TestPreviewOfAChangedCard(t *testing.T) {
	t.Parallel()
	p := painter(t)
	var wg sync.WaitGroup
	for side := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 8 {
				items := []Item{{Zone: ZoneCards, Widget: Find(Photo), Sample: true, Card: CardLarge}}
				for _, id := range []string{"core/date", "core/weather", "core/calendar"} {
					items = append(items, Item{Zone: ZoneCards, Widget: Find(id), Sample: true})
				}
				items = append(items, Item{Zone: ZoneCards, Widget: Find("core/ha-chart"), Sample: true,
					Card: []string{"", CardWide, CardTall, CardLarge}[i%4], Settings: map[string]any{"title": fmt.Sprint(side, i/4)}})
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				_, _, whole, err := p.PreviewJPEG(ctx, scene(LayoutDashboard, 1200, 1600, items...))
				cancel()
				assert.NoError(t, err)
				assert.True(t, whole)
			}
		}()
	}
	wg.Wait()
}

// What doesn't fit its card is told, to warn of it where a page is edited.
func TestPreviewTellsWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	p := painter(t)
	p.limit = func(*Widget) time.Duration { return pictureLimit }
	p.readyIn, p.layIn = pictureLimit, pictureLimit
	wide := custom(`<div style="width: 300px; height: 20px; background: red">Hi</div>`)
	wide.Sizes = []string{SizeCard}
	cut := func(cards int) (out []bool) {
		var items []Item
		for range cards {
			items = append(items, Item{Zone: ZoneCards, Widget: wide, Sample: true})
		}
		_, boxes, _, err := p.PreviewJPEG(context.Background(), scene(LayoutDashboard, 800, 480, items...))
		require.NoError(t, err)
		for _, b := range boxes {
			out = append(out, b.Cut)
		}
		return out
	}
	assert.Equal(t, []bool{false}, cut(1))
	assert.Equal(t, slices.Repeat([]bool{true}, 9), cut(9))
}

// Half a card is enough for each of ours.
func TestShortCardsFit(t *testing.T) {
	t.Parallel()
	p := painter(t)
	for _, size := range [][2]int{{800, 480}, {480, 800}, {400, 300}, {1200, 1600}} {
		var items []Item
		for _, w := range All() {
			if slices.Contains(w.Sizes, SizeCard) {
				items = append(items, Item{Zone: ZoneCards, Widget: w, Sample: true, Card: CardShort})
			}
		}
		// So many that they are in rows of half a card
		for len(items)%6 != 0 {
			items = append(items, items[0])
		}
		for some := range slices.Chunk(items, 6) {
			_, boxes, _, err := p.PreviewJPEG(context.Background(), scene(LayoutDashboard, size[0], size[1], some...))
			require.NoError(t, err)
			for _, b := range boxes {
				assert.False(t, b.Cut, "%s on %v", some[b.Item].Widget.ID, size)
			}
		}
	}
}

// The page Day at a glance has room for the three events it asks for.
func TestShortCalendarHasThreeEvents(t *testing.T) {
	t.Parallel()
	p := painter(t)
	short := func(id string) Item {
		return Item{Zone: ZoneCards, Widget: Find(id), Sample: true, Card: CardShort}
	}
	calendar := short(Calendar)
	calendar.Settings = map[string]any{"max": 3}
	for _, size := range [][2]int{{480, 800}, {800, 480}, {960, 680}, {1200, 1600}, {1600, 1200}, {1404, 1872}} {
		res := paint(t, p, scene(LayoutDashboard, size[0], size[1],
			Item{Zone: ZoneCards, Widget: Find(Photo), Sample: true, Card: CardLarge},
			short(Date), short(Weather), calendar, short(HAChart)))
		assert.Zero(t, res.Items[3].Dropped, "%v: %s", size, res.Items[3].Text)
		assert.False(t, res.Items[3].Cut, "%v", size)
	}
}

// On its card a photo can tell when it was taken, each its own day.
func TestPhotoCardWithItsDate(t *testing.T) {
	t.Parallel()
	p := painter(t)
	first, second := time.Date(2019, 7, 4, 12, 0, 0, 0, time.UTC), time.Date(2021, 3, 2, 12, 0, 0, 0, time.UTC)
	card := func(at *time.Time, settings map[string]any) Item {
		return Item{Zone: ZoneCards, Widget: Find(Photo), Taken: at, TakenLocal: true, Settings: settings,
			Data: map[string]any{"photo": Find(Photo).Sample.Data["photo"]}}
	}
	on := map[string]any{"taken": true}
	for _, size := range [][2]int{{800, 480}, {400, 300}} {
		s := scene(LayoutDashboard, size[0], size[1], card(&first, on),
			card(&second, map[string]any{"taken": true, "format": "2006-01-02"}), card(nil, on), card(&first, nil))
		s.Taken = &first // As the page's first photo
		res := paint(t, p, s)
		require.Len(t, res.Items, 4)
		for i, want := range []string{"Jul 04, 2019", "2021-03-02", "", ""} {
			if want == "" {
				assert.Empty(t, res.Items[i].Text, i)
			} else {
				assert.Contains(t, res.Items[i].Text, want)
			}
		}
		_, boxes, _, err := p.PreviewJPEG(context.Background(), s)
		require.NoError(t, err)
		for _, b := range boxes {
			assert.False(t, b.Cut, "%d on %v", b.Item, size)
			// On paper in the corner, and nowhere else
			shade := func(x, y float64) uint32 { r, _, _, _ := res.Image.At(int(x), int(y)).RGBA(); return r >> 8 }
			assert.Equal(t, b.Item < 2, shade(b.X+b.Width/20, b.Y+b.Height-3) > 250, "%d on %v", b.Item, size)
			assert.Less(t, shade(b.X+b.Width*0.9, b.Y+b.Height-8), uint32(250))
		}
	}
}

// foreign is a widget of ours as if someone else had made it: read from the
// same files, under another name.
func foreign(t *testing.T, id string) *Widget {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range []string{"widget.yaml", "widget.html", "sample.json"} {
		raw, err := coreFiles.ReadFile(id + "/" + name)
		require.NoError(t, err)
		files[name] = &fstest.MapFile{Data: bytes.Replace(raw, []byte("id: "+id), []byte("id: "+strings.Replace(id, "core/", "ada/", 1)), 1)}
	}
	w, err := Load(files)
	require.NoError(t, err)
	require.NotEqual(t, id, w.ID)
	return w
}

// Our widgets have nothing that others can't have. Only Photo is one of its
// own: nobody else's gets at the photos.
func TestOurWidgetsAreLikeAnyoneElses(t *testing.T) {
	t.Parallel()
	folders, err := coreFiles.ReadDir("core")
	require.NoError(t, err)
	assert.Len(t, All(), len(folders), "each folder is offered")
	p := painter(t)
	// It is about how they look, also on a busy computer
	p.limit = func(*Widget) time.Duration { return pictureLimit }
	p.readyIn, p.layIn = pictureLimit, pictureLimit
	pages := map[string][2][]Item{} // By layout: ours, and the same ones renamed
	for _, ours := range All() {
		assert.NotEmpty(t, ours.Icon, ours.ID)
		if ours.ID == Photo {
			continue
		}
		theirs := foreign(t, ours.ID)
		for layout, zone := range map[string]string{LayoutDashboard: ZoneCards, LayoutPanel: ZoneStart, LayoutOverlay: ZoneStart} {
			if slices.Contains(ours.Sizes, SizeOf(layout, zone)) {
				both := pages[layout]
				both[0] = append(both[0], Item{Zone: zone, Widget: ours, Sample: true})
				both[1] = append(both[1], Item{Zone: zone, Widget: theirs, Sample: true})
				pages[layout] = both
			}
		}
	}
	for layout, both := range pages {
		for _, size := range [][2]int{{1600, 1200}, {1200, 1600}} { // In portrait the panel turns into a strip
			draw := func(items []Item) image.Image {
				s := scene(layout, size[0], size[1], items...)
				s.Page = s.Turned(size[0], size[1])
				return paint(t, p, s).Image
			}
			// As many as fit: past their own space others' are cut off
			count := 2
			if layout == LayoutDashboard {
				count = MaxItems
			}
			for at := 0; at < len(both[0]); at += count {
				end := min(at+count, len(both[0]))
				ours, theirs := draw(both[0][at:end]).(*image.RGBA), draw(both[1][at:end]).(*image.RGBA)
				assert.True(t, bytes.Equal(ours.Pix, theirs.Pix), "%s from %s on %v", layout, both[0][at].Widget.ID, size)
			}
		}
	}
}

// The web page has a picture for each icon there can be.
func TestIconsAreKnownToTheWebPage(t *testing.T) {
	source, err := os.ReadFile("../../../webapp/src/utils/pages.ts")
	require.NoError(t, err)
	_, icons, found := strings.Cut(string(source), "ICONS: Record<string, string> = {")
	require.True(t, found)
	icons, _, _ = strings.Cut(icons, "}")
	for _, name := range Icons {
		assert.Contains(t, icons, "\n  "+name+": 'mdi-")
	}
}

// The first answer is forgotten before the later ones. Its page is open then
// when it comes to one that is remembered, and has to be brought along.
func TestPreviewWithStepsForgotten(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := scene(LayoutDashboard, 800, 480, Item{Zone: ZoneCards, Widget: Find(HAValue), Sample: true, Settings: map[string]any{"title": "Attic"}})
	draw := func() []byte {
		shot, _, whole, err := p.PreviewJPEG(context.Background(), s)
		require.NoError(t, err)
		assert.True(t, whole)
		return shot
	}
	first := draw()
	require.Greater(t, p.memo.used.Len(), 2)
	for _, one := range []*list.Element{p.memo.used.Front(), p.memo.used.Back()} {
		delete(p.memo.known, p.memo.used.Remove(one).(answer).key)
	}
	assert.True(t, bytes.Equal(first, draw()))
}

// It says so when something is missing, for it to be drawn again.
func TestPreviewNotWhole(t *testing.T) {
	t.Parallel()
	p := painter(t)
	weather := Item{Zone: ZoneCards, Widget: Find(Weather), Settings: map[string]any{"place": map[string]any{"lat": 1, "lon": 2}}}
	whole := func(items ...Item) bool {
		_, _, whole, err := p.PreviewJPEG(context.Background(), scene(LayoutDashboard, 800, 480, items...))
		require.NoError(t, err)
		return whole
	}
	assert.False(t, whole(weather), "nobody knows the weather")
	weather.Sample = true
	assert.True(t, whole(weather))
}

func TestMemoHasALimit(t *testing.T) {
	var m memo
	for i := range 4 {
		m.add(fmt.Sprint(i), make([]byte, memoRoom/3))
		m.get("0") // Used all the time
	}
	_, ok := m.get("0")
	assert.True(t, ok)
	_, ok = m.get("1")
	assert.False(t, ok)
	assert.LessOrEqual(t, m.size, memoRoom)
	assert.Len(t, m.known, m.used.Len())
}

// The boxes tell where to tap an item in a preview.
func TestPreviewBoxes(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := scene(LayoutPanel, 800, 480, Item{Zone: ZoneStart, Widget: Find(Date)}, Item{Zone: ZonePhoto, Widget: Find(Photo)})
	s.Photo = solid(800, 480, blue)
	shot, boxes, _, err := p.PreviewJPEG(context.Background(), s)
	require.NoError(t, err)
	img, err := jpeg.Decode(bytes.NewReader(shot))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 800, 480), img.Bounds())
	assert.True(t, isBlue(img, 100, 100), "the photo is on it")
	require.Len(t, boxes, 2)
	assert.Equal(t, Box{Item: 1, Width: 640, Height: 480}, boxes[0], "the photo, below the others")
	assert.Equal(t, 0, boxes[1].Item)
	assert.Greater(t, boxes[1].X, 640.0)
	assert.NotEmpty(t, boxes[1].Text)

	card := Item{Zone: ZoneCards, Widget: Find(Date)}
	_, boxes, _, err = p.PreviewJPEG(context.Background(), scene(LayoutDashboard, 800, 480, card, Item{Zone: ZoneCards, Widget: custom("")}, card))
	require.NoError(t, err)
	require.Len(t, boxes, 2)
	assert.Equal(t, []int{0, 2}, []int{boxes[0].Item, boxes[1].Item}, "not one that shows nothing")
	assert.Greater(t, boxes[0].Width, 350.0, "the whole card")
}

func TestCardDropsWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	p := painter(t)
	items := []map[string]any{}
	for i := range 40 {
		items = append(items, map[string]any{"title": fmt.Sprintf("Thing %d.", i), "due": ""})
	}
	list := Item{Zone: ZoneCards, Widget: Find(HATodo), Settings: map[string]any{"entity": "todo.a"}}
	s := scene(LayoutDashboard, 800, 480, list, list, list)
	s.Sources[FromTodo] = always(map[string]any{"name": "Shop", "items": items})
	for _, item := range paint(t, p, s).Items {
		assert.False(t, item.Cut)
		assert.Contains(t, item.Text, "Thing 3.")
		assert.NotContains(t, item.Text, "Thing 39.")
	}
}

// What Home Assistant's widgets say when it gives nothing, or something old.
func TestHomeWidgetsWithoutData(t *testing.T) {
	t.Parallel()
	p := painter(t)
	var cards, lines []Item
	for _, id := range []string{HAValue, HAValues, HAChart, HACalendar, HATodo, HACamera} {
		settings := map[string]any{"entity": "sensor.a", "title": "Mine"}
		cards = append(cards, Item{Zone: ZoneCards, Widget: Find(id), Settings: settings})
		if id == HAValues {
			untitled := map[string]any{"entities": []any{"sensor.a"}}
			cards = append(cards, Item{Zone: ZoneCards, Widget: Find(id), Settings: untitled})
		}
		if id != HACamera {
			lines = append(lines, Item{Zone: ZoneBody, Widget: Find(id), Settings: settings})
		}
	}
	for i, item := range paint(t, p, scene(LayoutDashboard, 1200, 1600, cards...)).Items {
		assert.NoError(t, item.Err)
		assert.False(t, item.Empty, "%s keeps its place", cards[i].Widget.ID)
		assert.Empty(t, item.Problems)
	}
	for i, item := range paint(t, p, scene(LayoutPanel, 800, 480, lines...)).Items {
		assert.True(t, item.Empty, "%s leaves the room to the photo", lines[i].Widget.ID)
	}
	s := scene(LayoutDashboard, 800, 480, cards[0])
	s.Sources[FromState] = always(map[string]any{"name": "Hall", "text": "21", "unit": "°C", "stale": "09:12"})
	assert.Contains(t, paint(t, p, s).Items[0].Text, "Mine (09:12)")
}
