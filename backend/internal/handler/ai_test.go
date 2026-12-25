package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

func TestAIGenerateMakesAPictureWithTheServersKey(t *testing.T) {
	a := newTestApp(t)
	var asked map[string]any
	var key string
	picture := base64.StdEncoding.EncodeToString(jpegBytes(t, 30, 45))
	reply := func(w http.ResponseWriter) {
		json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": picture}}})
	}
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		asked = nil
		assert.NoError(t, json.Unmarshal(data, &asked))
		reply(w)
	}))
	t.Cleanup(openai.Close)
	blockExternalHTTP(t, map[string]*httptest.Server{"api.openai.com": openai})
	body := map[string]any{
		"provider": "openai", "model": "gpt-image-2.6-sunburst", "prompt": " a fox ", "orientation": "portrait",
	}

	rec := a.admin(http.MethodPost, "/api/ai/generate", body)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Contains(t, rec.Body.String(), "API key not configured")

	require.NoError(t, a.settings.Set("openai_api_key", "sk-server"))
	rec = a.admin(http.MethodPost, "/api/ai/generate", body)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, "image/jpeg", http.DetectContentType(rec.Body.Bytes()))
	assert.Equal(t, "Bearer sk-server", key)
	assert.Equal(t, "a fox", asked["prompt"])
	assert.Equal(t, "gpt-image-2.6-sunburst", asked["model"])
	assert.Equal(t, "1024x1536", asked["size"])

	// What the provider said, without its JSON
	reply = func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"message":"You are out of credits.","type":"quota"}}`))
	}
	rec = a.admin(http.MethodPost, "/api/ai/generate", body)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Equal(t, "OpenAI API error 429: You are out of credits.", decodeJSON[map[string]string](t, rec)["error"])
}

// The model comes from the client, and the request carries the server's key.
func TestAIGenerateModelCantLeadElsewhere(t *testing.T) {
	a := newTestApp(t)
	require.NoError(t, a.settings.Set("google_api_key", "gk"))
	var path, query string
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.EscapedPath(), r.URL.RawQuery
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("<html>" + strings.Repeat("no ", 500)))
	}))
	t.Cleanup(google.Close)
	blockExternalHTTP(t, map[string]*httptest.Server{"generativelanguage.googleapis.com": google})
	rec := a.admin(http.MethodPost, "/api/ai/generate", map[string]any{
		"provider": "google", "model": "../../v1beta/files?a=b#", "prompt": "a fox",
	})
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Equal(t, "/v1beta/models/..%2F..%2Fv1beta%2Ffiles%3Fa=b%23:generateContent", path)
	assert.Empty(t, query)
	assert.Less(t, len(rec.Body.String()), 500)
}

// Whichever request is under way when the client leaves, it ends.
func TestAIGenerateStopsWithItsClient(t *testing.T) {
	for name, c := range map[string]struct{ provider, slow string }{
		"openai":              {"openai", "api.openai.com"},
		"openai's own answer": {"openai", "pictures.example"},
		"google":              {"google", "generativelanguage.googleapis.com"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp(t)
			require.NoError(t, a.settings.Set(c.provider+"_api_key", "k"))
			ctx, leave := context.WithCancel(context.Background())
			defer leave()
			stopped := make(chan struct{})
			slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				leave()
				select {
				case <-r.Context().Done():
					close(stopped)
				case <-time.After(5 * time.Second):
				}
			}))
			t.Cleanup(slow.Close)
			quick := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"data":[{"url":"http://pictures.example/fox.png"}]}`))
			}))
			t.Cleanup(quick.Close)
			blockExternalHTTP(t, map[string]*httptest.Server{"api.openai.com": quick})
			blockExternalHTTP(t, map[string]*httptest.Server{c.slow: slow})

			req := httptest.NewRequest(http.MethodPost, "/api/ai/generate",
				strings.NewReader(`{"provider":"`+c.provider+`","prompt":"a fox"}`)).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+a.token)
			a.e.ServeHTTP(httptest.NewRecorder(), req)
			require.Error(t, ctx.Err(), "the service was never asked")
			select {
			case <-stopped:
			case <-time.After(6 * time.Second):
				t.Fatal("the request to the service went on")
			}
		})
	}
}

func TestAIGenerateChecksWhatItIsAsked(t *testing.T) {
	a := newTestApp(t)
	for _, body := range []map[string]any{
		{"provider": "openai", "prompt": "  "},
		{"provider": "midjourney", "prompt": "a fox"},
		{"provider": "google", "prompt": "a fox", "orientation": "round"},
		{"provider": "openai", "prompt": strings.Repeat("fox ", 9000)},
	} {
		assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, "/api/ai/generate", body).Code, "%v", body)
	}
	// It costs the owner money: not for frames, nor without a login
	_, tok := a.device(model.Device{})
	body := map[string]any{"provider": "openai", "prompt": "a fox"}
	assert.Equal(t, http.StatusForbidden, a.request(http.MethodPost, "/api/ai/generate", body, tok).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/ai/generate", body, "").Code)
}
