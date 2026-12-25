package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

var settingsDBCounter atomic.Int64

// settingsWith is a settings service over its own database holding kv.
func settingsWith(t *testing.T, kv map[string]string) *SettingsService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:settings_%d?mode=memory&cache=shared", settingsDBCounter.Add(1))), &gorm.Config{})
	require.NoError(t, err)
	serialiseTestDB(t, db)
	require.NoError(t, db.AutoMigrate(&model.Setting{}))
	s := NewSettingsService(db)
	for k, v := range kv {
		require.NoError(t, s.Set(k, v))
	}
	return s
}

// fakeImageAPI records the last request it got and answers with respond.
type fakeImageAPI struct {
	srv     *httptest.Server
	path    string
	headers http.Header
	body    map[string]any
}

func newFakeImageAPI(t *testing.T, respond func(w http.ResponseWriter, r *http.Request)) *fakeImageAPI {
	t.Helper()
	f := &fakeImageAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path, f.headers = r.URL.Path, r.Header.Clone()
		data, _ := io.ReadAll(r.Body)
		f.body = nil
		_ = json.Unmarshal(data, &f.body)
		respond(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func TestGenerateValidatesTheDevice(t *testing.T) {
	svc := NewAIGenerationService(settingsWith(t, nil))
	cases := []struct {
		name string
		dev  model.Device
		msg  string
	}{
		{"no prompt", model.Device{Name: "F", AIProvider: "openai", AIModel: "m"}, "AI prompt not configured"},
		{"no provider", model.Device{Name: "F", AIPrompt: "cat", AIModel: "m"}, "AI provider not configured"},
		{"no model", model.Device{Name: "F", AIPrompt: "cat", AIProvider: "openai"}, "AI model not configured"},
		{"unknown provider", model.Device{Name: "F", AIPrompt: "cat", AIProvider: "midjourney", AIModel: "m"}, "unsupported AI provider"},
		{"openai without key", model.Device{Name: "F", AIPrompt: "cat", AIProvider: "openai", AIModel: "m"}, "OpenAI API key not configured"},
		{"google without key", model.Device{Name: "F", AIPrompt: "cat", AIProvider: "google", AIModel: "m"}, "Google API key not configured"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Generate(&tc.dev)
			assert.ErrorContains(t, err, tc.msg)
		})
	}
}

func TestGenerateOpenAIRequestAndBase64Response(t *testing.T) {
	png := testJPEG(t, 30, 20)
	api := newFakeImageAPI(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(png)}}})
	})
	fakeHosts(t, map[string]*httptest.Server{"api.openai.com": api.srv})
	svc := NewAIGenerationService(settingsWith(t, map[string]string{"openai_api_key": "sk-test"}))

	cases := []struct {
		name       string
		dev        model.Device
		wantSize   string
		wantModel  string
		wantPrompt string
	}{
		{"landscape", model.Device{Width: 800, Height: 480, AIModel: "gpt-image-2.6-flare"}, "1536x1024", "gpt-image-2.6-flare", "a lighthouse"},
		{"portrait by size", model.Device{Width: 480, Height: 800, AIModel: "dall-e-3"}, "1024x1536", DefaultOpenAIModel, "a lighthouse"},
		{"orientation wins over size", model.Device{Width: 480, Height: 800, Orientation: "landscape", AIModel: "m"}, "1536x1024", "m", "a lighthouse"},
		{"explicit portrait", model.Device{Width: 800, Height: 480, Orientation: "portrait", AIModel: "m"}, "1024x1536", "m", "a lighthouse"},
		{"grayscale panel", model.Device{Width: 800, Height: 480, DisplayType: "gc16", AIModel: "m"}, "1536x1024", "m", "a lighthouse Black and white, grayscale, high tonal contrast."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.dev.Name, tc.dev.AIProvider, tc.dev.AIPrompt = "F", "openai", "a lighthouse"
			img, err := svc.Generate(&tc.dev)
			require.NoError(t, err)
			assert.Equal(t, image.Rect(0, 0, 30, 20), img.Bounds())
			assert.Equal(t, "/v1/images/generations", api.path)
			assert.Equal(t, "Bearer sk-test", api.headers.Get("Authorization"))
			assert.Equal(t, tc.wantSize, api.body["size"])
			assert.Equal(t, tc.wantModel, api.body["model"])
			assert.Equal(t, tc.wantPrompt, api.body["prompt"])
			assert.Equal(t, "medium", api.body["quality"])
		})
	}
}

func TestGenerateOpenAIDownloadsURLResponses(t *testing.T) {
	jpg := testJPEG(t, 12, 8)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(jpg) }))
	defer cdn.Close()
	api := newFakeImageAPI(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"url":%q}]}`, cdn.URL+"/img.jpg")
	})
	fakeHosts(t, map[string]*httptest.Server{"api.openai.com": api.srv})
	svc := NewAIGenerationService(settingsWith(t, map[string]string{"openai_api_key": "k"}))

	img, err := svc.Generate(&model.Device{Name: "F", AIProvider: "openai", AIModel: "m", AIPrompt: "p"})
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 12, 8), img.Bounds())
}

func TestGenerateOpenAIErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		msg    string
	}{
		{"api error", http.StatusBadRequest, `{"error":{"message":"bad prompt"}}`, "OpenAI API error 400"},
		{"not json", http.StatusOK, `<html>`, "failed to parse response"},
		{"empty data", http.StatusOK, `{"data":[]}`, "no image data in OpenAI response"},
		{"neither b64 nor url", http.StatusOK, `{"data":[{}]}`, "no image data in OpenAI response"},
		{"bad base64", http.StatusOK, `{"data":[{"b64_json":"%%%"}]}`, "failed to decode base64 image"},
		{"not an image", http.StatusOK, `{"data":[{"b64_json":"aGVsbG8="}]}`, "failed to decode image"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newFakeImageAPI(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			fakeHosts(t, map[string]*httptest.Server{"api.openai.com": api.srv})
			svc := NewAIGenerationService(settingsWith(t, map[string]string{"openai_api_key": "k"}))
			_, err := svc.Generate(&model.Device{Name: "F", AIProvider: "openai", AIModel: "m", AIPrompt: "p"})
			assert.ErrorContains(t, err, tc.msg)
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		fakeHosts(t, nil)
		svc := NewAIGenerationService(settingsWith(t, map[string]string{"openai_api_key": "k"}))
		_, err := svc.Generate(&model.Device{Name: "F", AIProvider: "openai", AIModel: "m", AIPrompt: "p"})
		assert.ErrorContains(t, err, "OpenAI API request failed")
	})
}

func TestGenerateGeminiRequestAndResponse(t *testing.T) {
	jpg := testJPEG(t, 16, 12)
	api := newFakeImageAPI(t, func(w http.ResponseWriter, r *http.Request) {
		// The image need not be the first part.
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"text": "here you go"},
			map[string]any{"inlineData": map[string]any{"mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(jpg)}},
		}}}}})
	})
	fakeHosts(t, map[string]*httptest.Server{"generativelanguage.googleapis.com": api.srv})
	svc := NewAIGenerationService(settingsWith(t, map[string]string{"google_api_key": "gk"}))

	cases := []struct {
		name       string
		dev        model.Device
		wantPath   string
		wantAspect string
		wantSize   any
	}{
		{"the newest model", model.Device{Width: 800, Height: 480, AIModel: "gemini-nano-banana-3"}, "/v1beta/models/gemini-nano-banana-3:generateContent", "4:3", "1K"},
		{"1K for a small panel", model.Device{Width: 800, Height: 480, AIModel: "gemini-nano-banana-2.1"}, "/v1beta/models/gemini-nano-banana-2.1:generateContent", "4:3", "1K"},
		{"2K for a mid panel", model.Device{Width: 1200, Height: 1600, AIModel: "gemini-3-pro-image"}, "/v1beta/models/gemini-3-pro-image:generateContent", "3:4", "2K"},
		{"4K for a big panel", model.Device{Width: 2560, Height: 1440, AIModel: "gemini-3.1-flash-image"}, "/v1beta/models/gemini-3.1-flash-image:generateContent", "4:3", "4K"},
		{"no size for other models", model.Device{Width: 800, Height: 480, AIModel: "gemini-other"}, "/v1beta/models/gemini-other:generateContent", "4:3", nil},
		{"retired model upgraded", model.Device{Width: 800, Height: 480, AIModel: "gemini-2.5-flash-image"}, "/v1beta/models/" + DefaultGeminiModel + ":generateContent", "4:3", "1K"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.dev.Name, tc.dev.AIProvider, tc.dev.AIPrompt = "F", "google", "a fox"
			img, err := svc.Generate(&tc.dev)
			require.NoError(t, err)
			assert.Equal(t, image.Rect(0, 0, 16, 12), img.Bounds())
			assert.Equal(t, tc.wantPath, api.path)
			assert.Equal(t, "gk", api.headers.Get("x-goog-api-key"), "the key goes in a header, not the URL")
			cfg := api.body["generationConfig"].(map[string]any)
			imgCfg := cfg["imageConfig"].(map[string]any)
			assert.Equal(t, tc.wantAspect, imgCfg["aspectRatio"])
			assert.Equal(t, tc.wantSize, imgCfg["imageSize"])
			assert.Equal(t, []any{"IMAGE"}, cfg["responseModalities"])
			// Other models answer an error to the field
			if strings.Contains(tc.wantPath, "gemini-nano-banana-3:") {
				assert.Equal(t, "OPAQUE", imgCfg["background"])
			} else {
				assert.NotContains(t, imgCfg, "background")
			}
		})
	}
}

func TestGenerateGeminiErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		msg    string
	}{
		{"api error", http.StatusForbidden, `{"error":"quota"}`, "Gemini API error 403"},
		{"not json", http.StatusOK, `nope`, "failed to parse response"},
		{"no candidates", http.StatusOK, `{"candidates":[]}`, "no image data in Gemini response"},
		{"text only", http.StatusOK, `{"candidates":[{"content":{"parts":[{"text":"sorry"}]}}]}`, "no image data in Gemini response"},
		{"bad base64", http.StatusOK, `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"%%%"}}]}}]}`, "failed to decode base64 image"},
		{"not an image", http.StatusOK, `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"aGVsbG8="}}]}}]}`, "failed to decode image"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newFakeImageAPI(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			fakeHosts(t, map[string]*httptest.Server{"generativelanguage.googleapis.com": api.srv})
			svc := NewAIGenerationService(settingsWith(t, map[string]string{"google_api_key": "k"}))
			_, err := svc.Generate(&model.Device{Name: "F", AIProvider: "google", AIModel: "m", AIPrompt: "p"})
			assert.ErrorContains(t, err, tc.msg)
		})
	}
}

func TestAIGenerationSourceNeedsADevice(t *testing.T) {
	src := NewAIGenerationSource(NewAIGenerationService(settingsWith(t, nil)))
	assert.Equal(t, model.SourceAIGeneration, src.Name())
	_, err := src.Fetch(&imagesource.Request{})
	assert.ErrorContains(t, err, "requires a configured device")
	_, err = src.Fetch(&imagesource.Request{Device: &model.Device{Name: "F"}})
	assert.ErrorContains(t, err, "AI prompt not configured")
}
