package handler

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// A stored secret is never sent to a server it wasn't entered for: an edit
// that moves a connection to another server must enter it again.
func TestApplyConfigWantsTheSecretAgainForAnotherServer(t *testing.T) {
	synology := func() model.Connection {
		c := model.Connection{Source: model.SourceSynologyPhotos}
		require.NoError(t, applyConfig(&c, map[string]any{
			"url": "https://nas.lan:5001", "account": "me", "password": "secret",
		}))
		return c
	}
	immich := func() model.Connection {
		c := model.Connection{Source: model.SourceImmich}
		require.NoError(t, applyConfig(&c, map[string]any{
			"url": "https://immich.lan", "api_key": "key",
		}))
		return c
	}

	// Another host, port or scheme, without the secret: refused
	for _, u := range []string{"https://evil.example:5001", "https://nas.lan:5002", "http://nas.lan:5001"} {
		c := synology()
		assert.Error(t, applyConfig(&c, map[string]any{"url": u}), u)
	}
	c := immich()
	assert.Error(t, applyConfig(&c, map[string]any{"url": "https://evil.example"}))

	// With the secret entered again: fine
	c = synology()
	require.NoError(t, applyConfig(&c, map[string]any{"url": "https://nas2.lan:5001", "password": "new"}))
	assert.Equal(t, "new", c.SynologyConfig().Password)
	c = immich()
	require.NoError(t, applyConfig(&c, map[string]any{"url": "https://immich2.lan", "api_key": "key2"}))
	assert.Equal(t, "key2", c.ImmichConfig().APIKey)

	// Same server -- a path, a trailing slash, the host's case -- or no URL
	// change at all: a blank secret keeps the stored one
	for _, u := range []string{"https://nas.lan:5001/", "https://NAS.lan:5001", "https://nas.lan:5001/photo"} {
		c = synology()
		require.NoError(t, applyConfig(&c, map[string]any{"url": u, "auto_sync_enabled": true}), u)
		assert.Equal(t, "secret", c.SynologyConfig().Password)
	}
	c = immich()
	require.NoError(t, applyConfig(&c, map[string]any{"auto_sync_enabled": true}))
	assert.Equal(t, "key", c.ImmichConfig().APIKey)
}

// A Nextcloud connection's credentials come only from the login flow: the
// API can neither read nor set them, and a new URL drops them.
func TestApplyConfigNextcloudCredentials(t *testing.T) {
	signedIn := func() model.Connection {
		c := model.Connection{Source: model.SourceNextcloudMemories}
		require.NoError(t, c.EncodeConfig(model.NextcloudConfig{URL: "https://cloud.lan", Username: "alice", AppPassword: "app-pw"}))
		return c
	}

	// PUT can't set them, on a new connection or a signed-in one.
	c := model.Connection{Source: model.SourceNextcloudMemories}
	require.NoError(t, applyConfig(&c, map[string]any{"url": "https://cloud.lan/", "username": "mallory", "app_password": "planted"}))
	assert.Equal(t, model.NextcloudConfig{URL: "https://cloud.lan", MemoryMode: "", AutoSyncIntervalMinutes: 60}, c.NextcloudConfig())
	c = signedIn()
	require.NoError(t, applyConfig(&c, map[string]any{"username": "mallory", "app_password": "planted", "memory_mode": "latest"}))
	assert.Equal(t, "alice", c.NextcloudConfig().Username)
	assert.Equal(t, "app-pw", c.NextcloudConfig().AppPassword)
	assert.Equal(t, "latest", c.NextcloudConfig().MemoryMode)

	// The same URL keeps them; any other URL, even on the same host, drops them.
	c = signedIn()
	require.NoError(t, applyConfig(&c, map[string]any{"url": "https://cloud.lan/", "auto_sync_enabled": true}))
	assert.Equal(t, "app-pw", c.NextcloudConfig().AppPassword)
	for _, u := range []string{"https://evil.example", "http://cloud.lan", "https://cloud.lan/nextcloud"} {
		c = signedIn()
		require.NoError(t, applyConfig(&c, map[string]any{"url": u, "app_password": "planted"}), u)
		cfg := c.NextcloudConfig()
		assert.Empty(t, cfg.Username, u)
		assert.Empty(t, cfg.AppPassword, u)
	}

	// The view reports whether there is one, never the app password itself.
	h := &ConnectionsHandler{}
	c = signedIn()
	c.Name = "Cloud"
	body, err := json.Marshal(h.view(c))
	require.NoError(t, err)
	assert.NotContains(t, string(body), "app-pw")
	assert.Contains(t, string(body), `"has_app_password":true`)
	assert.Contains(t, string(body), `"connected":true`)
}
