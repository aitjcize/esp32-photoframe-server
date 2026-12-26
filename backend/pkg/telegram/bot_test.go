package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tele "gopkg.in/telebot.v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

const testToken = "123:fake"

type sentMsg struct {
	method string
	chatID string
	text   string
}

// fakeBotAPI is a minimal Telegram Bot API: it answers getMe, records
// sendMessage/editMessageText, and serves one downloadable photo.
type fakeBotAPI struct {
	srv       *httptest.Server
	mu        sync.Mutex
	msgs      []sentMsg
	photo     []byte
	failEdit  bool
	failSend  atomic.Bool
	updates   chan []byte
	delivered chan sentMsg
}

func newFakeBotAPI(t *testing.T, photo []byte) *fakeBotAPI {
	t.Helper()
	f := &fakeBotAPI{photo: photo, updates: make(chan []byte, 4), delivered: make(chan sentMsg, 16)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	old := apiURL
	apiURL = f.srv.URL
	t.Cleanup(func() { apiURL = old })
	return f
}

func (f *fakeBotAPI) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/file/bot"+testToken+"/photos/p.png" {
		w.Write(f.photo)
		return
	}
	method := strings.TrimPrefix(r.URL.Path, "/bot"+testToken+"/")
	var params map[string]any
	_ = json.NewDecoder(r.Body).Decode(&params)
	str := func(k string) string {
		if v, ok := params[k]; ok {
			return fmt.Sprint(v)
		}
		return ""
	}
	switch method {
	case "getMe":
		w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Frame","username":"frame_bot"}}`))
	case "getUpdates":
		select {
		case u := <-f.updates:
			w.Write(u)
		case <-r.Context().Done():
		case <-time.After(50 * time.Millisecond):
			w.Write([]byte(`{"ok":true,"result":[]}`))
		}
	case "getFile":
		w.Write([]byte(`{"ok":true,"result":{"file_id":"f1","file_path":"photos/p.png"}}`))
	case "sendMessage", "editMessageText":
		if (method == "editMessageText" && f.failEdit) || (method == "sendMessage" && f.failSend.Load()) {
			w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: nope"}`))
			return
		}
		m := sentMsg{method: method, chatID: str("chat_id"), text: str("text")}
		f.mu.Lock()
		f.msgs = append(f.msgs, m)
		f.mu.Unlock()
		// Tests that never read delivered must not block the bot once
		// the buffer fills.
		select {
		case f.delivered <- m:
		default:
		}
		fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d,"chat":{"id":%s},"text":%q}}`, 10, m.chatID, m.text)
	default:
		w.Write([]byte(`{"ok":true,"result":true}`))
	}
}

func (f *fakeBotAPI) sent() []sentMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentMsg(nil), f.msgs...)
}

func (f *fakeBotAPI) last(t *testing.T) sentMsg {
	t.Helper()
	m := f.sent()
	require.NotEmpty(t, m)
	return m[len(m)-1]
}

type fakePusher struct {
	fail   map[string]bool
	errs   map[string]error
	pushed []string
	paths  []string
}

func (p *fakePusher) PushToHost(_ context.Context, d *model.Device, path string, _ map[string]string) error {
	if p.fail[d.Name] {
		return errors.New("offline")
	}
	if err := p.errs[d.Name]; err != nil {
		return err
	}
	p.pushed = append(p.pushed, d.Name)
	p.paths = append(p.paths, path)
	return nil
}

var dbSeq atomic.Int64

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:telegram_%d?mode=memory&cache=shared", dbSeq.Add(1))), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Image{}, &model.Album{}, &model.ImageAlbumMembership{}, &model.Device{}))
	return db
}

func pngBytes(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))))
	return b.Bytes()
}

type rig struct {
	api      *fakeBotAPI
	bot      *Bot
	db       *gorm.DB
	settings *memSettings
	pusher   *fakePusher
	dataDir  string
}

func newRig(t *testing.T, settings map[string]string) *rig {
	t.Helper()
	api := newFakeBotAPI(t, pngBytes(t, 30, 60))
	r := &rig{
		api:      api,
		db:       testDB(t),
		settings: &memSettings{m: settings},
		pusher:   &fakePusher{fail: map[string]bool{}},
		dataDir:  t.TempDir(),
	}
	bot, err := NewBot(testToken, r.db, r.dataDir, r.settings, r.pusher)
	require.NoError(t, err)
	r.bot = bot
	return r
}

func (r *rig) sendPhoto(t *testing.T, chatID int64, caption string) error {
	t.Helper()
	ctx := r.bot.b.NewContext(tele.Update{Message: &tele.Message{
		ID:      5,
		Chat:    &tele.Chat{ID: chatID},
		Caption: caption,
		Photo:   &tele.Photo{File: tele.File{FileID: "f1"}},
	}})
	return r.bot.handlePhoto(ctx)
}

func TestNewBotFailsOnRejectedToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	}))
	defer srv.Close()
	old := apiURL
	apiURL = srv.URL
	defer func() { apiURL = old }()
	_, err := NewBot(testToken, nil, t.TempDir(), &memSettings{m: map[string]string{}}, nil)
	assert.Error(t, err)
}

func TestHandlePhotoFromAllowedChatSavesToGallery(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111"})
	require.NoError(t, r.sendPhoto(t, 111, "sunset"))

	var imgs []model.Image
	require.NoError(t, r.db.Find(&imgs).Error)
	require.Len(t, imgs, 1)
	img := imgs[0]
	assert.Equal(t, model.SourceGallery, img.Source)
	assert.Equal(t, "sunset", img.Caption)
	assert.Equal(t, "pending", img.Status)
	assert.Equal(t, 30, img.Width)
	assert.Equal(t, 60, img.Height)
	assert.Equal(t, "portrait", img.Orientation)
	assert.Equal(t, filepath.Join(r.dataDir, "photos", "gallery"), filepath.Dir(img.FilePath))
	data, err := os.ReadFile(img.FilePath)
	require.NoError(t, err)
	assert.Equal(t, r.api.photo, data)

	last := r.api.last(t)
	assert.Equal(t, "111", last.chatID)
	assert.Contains(t, last.text, "Photo added to gallery! It will show up next time")
	assert.Empty(t, r.pusher.pushed, "no push unless enabled")
}

func TestHandlePhotoRefusesChatNotOnAllowList(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111"})
	require.NoError(t, r.sendPhoto(t, 222, ""))
	var n int64
	r.db.Model(&model.Image{}).Count(&n)
	assert.Zero(t, n)
	assert.Contains(t, r.api.last(t).text, "add its chat ID 222")
}

func TestHandlePhotoFirstChatClaimsUnclaimedBot(t *testing.T) {
	r := newRig(t, map[string]string{})
	require.NoError(t, r.sendPhoto(t, 333, ""))
	assert.Equal(t, "333", r.settings.m[AllowedChatsKey])
	var n int64
	r.db.Model(&model.Image{}).Count(&n)
	assert.EqualValues(t, 1, n)
}

func TestHandlePhotoRateLimitsAChat(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111"})
	now := time.Now()
	r.bot.access.now = func() time.Time { return now }
	for i := 0; i < photosPerChatPerHour; i++ {
		r.bot.access.takePhoto(111)
	}
	require.NoError(t, r.sendPhoto(t, 111, ""))
	assert.Contains(t, r.api.last(t).text, fmt.Sprintf("That's %d photos in the last hour", photosPerChatPerHour))
	var n int64
	r.db.Model(&model.Image{}).Count(&n)
	assert.Zero(t, n)
}

func TestHandlePhotoFilesUnderConfiguredGalleryAlbum(t *testing.T) {
	cases := []struct {
		name      string
		albumSet  func(galleryID, otherID uint) string
		wantFiled bool
	}{
		{"gallery album", func(g, _ uint) string { return fmt.Sprint(g) }, true},
		{"album from another source", func(_, o uint) string { return fmt.Sprint(o) }, false},
		{"deleted album", func(_, _ uint) string { return "999" }, false},
		{"garbage", func(_, _ uint) string { return "abc" }, false},
		{"zero", func(_, _ uint) string { return "0" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, map[string]string{AllowedChatsKey: "111"})
			gallery := model.Album{Source: model.SourceGallery, Name: "Family"}
			other := model.Album{Source: model.SourceImmich, Name: "Elsewhere"}
			require.NoError(t, r.db.Create(&gallery).Error)
			require.NoError(t, r.db.Create(&other).Error)
			r.settings.m["telegram_album_id"] = tc.albumSet(gallery.ID, other.ID)

			require.NoError(t, r.sendPhoto(t, 111, ""))
			var memberships []model.ImageAlbumMembership
			require.NoError(t, r.db.Find(&memberships).Error)
			if tc.wantFiled {
				require.Len(t, memberships, 1)
				assert.Equal(t, gallery.ID, memberships[0].AlbumID)
			} else {
				assert.Empty(t, memberships)
			}
		})
	}
}

func TestHandlePhotoPushesToTargetDevicesAndSummarizes(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111", "telegram_push_enabled": "true"})
	kitchen := model.Device{Name: "Kitchen", Host: "k.local"}
	hall := model.Device{Name: "Hall", Host: "h.local"}
	require.NoError(t, r.db.Create(&kitchen).Error)
	require.NoError(t, r.db.Create(&hall).Error)
	r.pusher.fail["Hall"] = true
	// Blank entries are skipped; a non-numeric ID and a missing device fail
	// without aborting the rest.
	r.settings.m["telegram_target_device_id"] = fmt.Sprintf("%d, ,%d,1 OR 1=1,404", kitchen.ID, hall.ID)

	require.NoError(t, r.sendPhoto(t, 111, ""))

	assert.Equal(t, []string{"Kitchen"}, r.pusher.pushed)
	var img model.Image
	require.NoError(t, r.db.First(&img).Error)
	assert.Equal(t, img.FilePath, r.pusher.paths[0])

	msgs := r.api.sent()
	require.Len(t, msgs, 2)
	assert.Equal(t, "sendMessage", msgs[0].method)
	assert.Equal(t, "Connecting to devices...", msgs[0].text)
	assert.Equal(t, "editMessageText", msgs[1].method)
	assert.Equal(t, "Photo added to gallery!\n✅ Kitchen\n❌ Hall (Offline/Failed)\n❌ ID \"1 OR 1=1\" (Offline/Failed)\n❌ ID 404 (Offline/Failed)\n", msgs[1].text)
}

func TestHandlePhotoSaysWhyAFrameRefused(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111", "telegram_push_enabled": "true"})
	d := model.Device{Name: "Hall"}
	require.NoError(t, r.db.Create(&d).Error)
	r.settings.m["telegram_target_device_id"] = fmt.Sprint(d.ID)
	r.pusher.errs = map[string]error{"Hall": fmt.Errorf("failed to push to device: %w",
		&photoframe.StatusError{StatusCode: 503, Message: "Installing a firmware update, try again in a minute"})}

	require.NoError(t, r.sendPhoto(t, 111, ""))
	msgs := r.api.sent()
	require.Len(t, msgs, 2)
	assert.Equal(t, "Photo added to gallery!\n❌ Hall (Installing a firmware update, try again in a minute)\n", msgs[1].text)
}

func TestHandlePhotoFallsBackToNewMessageWhenEditFails(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111", "telegram_push_enabled": "true"})
	d := model.Device{Name: "Den"}
	require.NoError(t, r.db.Create(&d).Error)
	r.settings.m["telegram_target_device_id"] = fmt.Sprint(d.ID)
	r.api.failEdit = true

	require.NoError(t, r.sendPhoto(t, 111, ""))
	msgs := r.api.sent()
	require.Len(t, msgs, 2)
	assert.Equal(t, "sendMessage", msgs[1].method)
	assert.Equal(t, "Photo added to gallery!\n✅ Den\n", msgs[1].text)
}

func TestHandlePhotoStatusMessageFailureIsReturned(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111", "telegram_push_enabled": "true", "telegram_target_device_id": "1"})
	r.api.failSend.Store(true)
	assert.Error(t, r.sendPhoto(t, 111, ""))
	assert.Empty(t, r.pusher.pushed)
}

func TestHandlePhotoPushDisabledWithoutTargets(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111", "telegram_push_enabled": "true"})
	require.NoError(t, r.sendPhoto(t, 111, ""))
	assert.Contains(t, r.api.last(t).text, "It will show up next time")
}

func TestHandlePhotoReportsDownloadFailure(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111"})
	r.api.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/file/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		r.api.serve(w, req)
	})
	require.NoError(t, r.sendPhoto(t, 111, ""))
	assert.Contains(t, r.api.last(t).text, "Failed to download photo")
	var n int64
	r.db.Model(&model.Image{}).Count(&n)
	assert.Zero(t, n)
}

func TestHandlePhotoReportsGalleryDirFailure(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111"})
	// A file where the photos directory should be makes MkdirAll fail.
	require.NoError(t, os.WriteFile(filepath.Join(r.dataDir, "photos"), []byte("x"), 0o644))
	require.NoError(t, r.sendPhoto(t, 111, ""))
	assert.Equal(t, "Failed to create gallery directory.", r.api.last(t).text)
}

func TestHandlePhotoRemovesFileWhenSaveFails(t *testing.T) {
	r := newRig(t, map[string]string{AllowedChatsKey: "111"})
	require.NoError(t, r.db.Migrator().DropTable(&model.Image{}))
	require.NoError(t, r.sendPhoto(t, 111, ""))
	assert.Contains(t, r.api.last(t).text, "Failed to save photo")
	entries, _ := os.ReadDir(filepath.Join(r.dataDir, "photos", "gallery"))
	assert.Empty(t, entries, "the downloaded file is cleaned up")
}

func TestStartRoutesStartCommandThroughPoller(t *testing.T) {
	r := newRig(t, map[string]string{})
	r.bot.Start()
	defer r.bot.Stop()

	await := func() sentMsg {
		select {
		case m := <-r.api.delivered:
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("bot did not reply")
		}
		return sentMsg{}
	}
	update := func(id int, chat int64) []byte {
		return []byte(fmt.Sprintf(`{"ok":true,"result":[{"update_id":%d,"message":{"message_id":%d,"date":1,"chat":{"id":%d,"type":"private"},"text":"/start","entities":[{"type":"bot_command","offset":0,"length":6}]}}]}`, id, id, chat))
	}

	r.api.updates <- update(1, 444)
	m := await()
	assert.Equal(t, "444", m.chatID)
	assert.Contains(t, m.text, "This chat (ID 444) can now send photos")

	r.api.updates <- update(2, 444)
	assert.Equal(t, "Hello! Send me a photo to add it to the gallery.", await().text)

	r.api.updates <- update(3, 555)
	assert.Contains(t, await().text, "add its chat ID 555")
}

func TestDecodeDimensions(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, data, 0o644))
		return p
	}
	cases := []struct {
		name        string
		path        string
		w, h        int
		orientation string
	}{
		{"landscape png", write("l.png", pngBytes(t, 80, 40)), 80, 40, "landscape"},
		{"portrait png", write("p.png", pngBytes(t, 40, 80)), 40, 80, "portrait"},
		{"square is landscape", write("s.png", pngBytes(t, 50, 50)), 50, 50, "landscape"},
		{"not an image", write("x.bin", []byte("junk")), 0, 0, "landscape"},
		{"missing file", filepath.Join(dir, "missing"), 0, 0, "landscape"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, o := decodeDimensions(tc.path)
			assert.Equal(t, tc.w, w)
			assert.Equal(t, tc.h, h)
			assert.Equal(t, tc.orientation, o)
		})
	}
}
