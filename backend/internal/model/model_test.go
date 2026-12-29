package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeviceGrayscaleAndGrayLevels(t *testing.T) {
	cases := []struct {
		name       string
		dev        Device
		wantGray   bool
		wantLevels int
	}{
		{"color 6-color panel", Device{DisplayType: "e6", BoardName: "waveshare_photopainter_73"}, false, 0},
		{"empty display type", Device{}, false, 0},
		{"16-level gray panel", Device{DisplayType: "gc16"}, true, 16},
		{"4-level gray panel", Device{DisplayType: "gc4"}, true, 4},
		{"four-color panel", Device{DisplayType: "bwry"}, false, 0},
		{"black and white panel", Device{DisplayType: "bw"}, true, 2},
		{"black and white on a grayscale board", Device{BoardName: "seeedstudio_reterminal_e1003", DisplayType: DisplayTypeBW}, true, 2},
		{"bw must match exactly", Device{DisplayType: "bwr"}, false, 0},
		{"unknown gc variant defaults to 16", Device{DisplayType: "gcx"}, true, 16},
		{"E1003 board is gray without display type", Device{BoardName: "seeedstudio_reterminal_e1003"}, true, 16},
		{"E1003 board with gc4 reports 4", Device{BoardName: "seeedstudio_reterminal_e1003", DisplayType: "gc4"}, true, 4},
		{"prefix must be at start", Device{DisplayType: "xgc4"}, false, 0},
		{"a panel that dithers itself gets color", Device{DisplayType: DisplayTypeSkipDithering}, false, 0},
		{"even on a grayscale board", Device{BoardName: "seeedstudio_reterminal_e1003", DisplayType: DisplayTypeSkipDithering}, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantGray, tc.dev.IsGrayscale())
			assert.Equal(t, tc.wantLevels, tc.dev.GrayLevels())
		})
	}
}

func TestKnownDisplayType(t *testing.T) {
	for _, dt := range []string{"spectra6", "bwry", "gc16", "gc4", "bw", "skip-dithering"} {
		assert.Equal(t, dt, KnownDisplayType(dt))
	}
	for _, dt := range []string{"", "rgb", "gcx", "GC16", "spectra6 ", "skip_dithering", "BW", "bwr"} {
		assert.Empty(t, KnownDisplayType(dt), dt)
	}
}

func TestDeviceAfterFindSetsHTTPPasswordSet(t *testing.T) {
	d := &Device{HTTPPassword: "secret"}
	require.NoError(t, d.AfterFind(nil))
	assert.True(t, d.HTTPPasswordSet)

	d = &Device{HTTPPasswordSet: true}
	require.NoError(t, d.AfterFind(nil))
	assert.False(t, d.HTTPPasswordSet, "an empty password clears the flag")
}

func TestIsTopicSourceAndIsConnectionSource(t *testing.T) {
	cases := []struct {
		source         string
		wantTopic      bool
		wantConnection bool
	}{
		{SourceUnsplash, true, true},
		{SourcePexels, true, true},
		{SourceImmich, false, true},
		{SourceSynologyPhotos, false, true},
		{SourceGooglePhotos, false, true},
		{SourceGoogleCalendar, false, true},
		{SourceGallery, false, false},
		{SourceURLProxy, false, false},
		{SourceAIGeneration, false, false},
		{SourceFractal, false, false},
		{"", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			assert.Equal(t, tc.wantTopic, IsTopicSource(tc.source))
			assert.Equal(t, tc.wantConnection, IsConnectionSource(tc.source))
		})
	}
}

func TestGoogleStateConnected(t *testing.T) {
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Hour)
	cases := []struct {
		name string
		st   GoogleState
		want bool
	}{
		{"empty", GoogleState{}, false},
		{"refresh token alone", GoogleState{RefreshToken: "r"}, true},
		{"refresh token with expired access", GoogleState{RefreshToken: "r", AccessToken: "a", Expiry: past}, true},
		{"valid access token", GoogleState{AccessToken: "a", Expiry: future}, true},
		{"expired access token", GoogleState{AccessToken: "a", Expiry: past}, false},
		{"access token without expiry", GoogleState{AccessToken: "a"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.st.Connected())
		})
	}
}

func TestConnectionConfigRoundTrip(t *testing.T) {
	c := &Connection{}
	in := ImmichConfig{URL: "http://immich", APIKey: "k", MemoryMode: "all", AutoSyncEnabled: true, AutoSyncIntervalMinutes: 15}
	require.NoError(t, c.EncodeConfig(in))
	assert.JSONEq(t, `{"url":"http://immich","api_key":"k","memory_mode":"all","auto_sync_enabled":true,"auto_sync_interval_minutes":15}`, c.Config)
	assert.Equal(t, in, c.ImmichConfig())

	nc := NextcloudConfig{URL: "https://cloud", Username: "alice", AppPassword: "pw", MemoryMode: "latest", AutoSyncIntervalMinutes: 60}
	require.NoError(t, c.EncodeConfig(nc))
	assert.Equal(t, nc, c.NextcloudConfig())
}

func TestConnectionEncodeConfigRejectsUnmarshalable(t *testing.T) {
	c := &Connection{Config: "{}"}
	require.Error(t, c.EncodeConfig(func() {}))
	assert.Equal(t, "{}", c.Config, "a failed encode leaves the stored config alone")
}

func TestConnectionDecodeBlankIsNoop(t *testing.T) {
	for _, blank := range []string{"", "   ", "\n"} {
		c := &Connection{Config: blank, State: blank}
		cfg := SynologyConfig{URL: "keep"}
		require.NoError(t, c.DecodeConfig(&cfg))
		assert.Equal(t, "keep", cfg.URL)
		st := SynologyState{SID: "keep"}
		require.NoError(t, c.DecodeState(&st))
		assert.Equal(t, "keep", st.SID)
	}
}

func TestConnectionDecodeInvalidJSON(t *testing.T) {
	c := &Connection{Config: "{not json", State: "[1"}
	var cfg TopicConfig
	assert.Error(t, c.DecodeConfig(&cfg))
	var st GoogleState
	assert.Error(t, c.DecodeState(&st))
	// The typed accessors swallow the error and return zero values.
	assert.Equal(t, TopicConfig{}, c.TopicConfig())
	assert.Equal(t, SynologyConfig{}, c.SynologyConfig())
	assert.Equal(t, ImmichConfig{}, c.ImmichConfig())
	assert.Equal(t, NextcloudConfig{}, c.NextcloudConfig())
	assert.Equal(t, SynologyState{}, c.SynologyState())
	assert.Equal(t, GoogleState{}, c.GoogleState())
}

func TestConnectionTypedAccessors(t *testing.T) {
	expiry := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	c := &Connection{
		Config: `{"url":"https://nas:5001","account":"me","password":"pw","skip_cert":true,"api_key":"topic-key","randomize_results":true,"auto_sync_enabled":true,"auto_sync_interval_minutes":30}`,
		State:  `{"sid":"S","did":"D","token":"T","access_token":"A","refresh_token":"R","expiry":"2030-01-02T03:04:05Z","email":"a@b.c"}`,
	}
	assert.Equal(t, SynologyConfig{URL: "https://nas:5001", Account: "me", Password: "pw", SkipCert: true, AutoSyncEnabled: true, AutoSyncIntervalMinutes: 30}, c.SynologyConfig())
	assert.Equal(t, TopicConfig{APIKey: "topic-key", RandomizeResults: true, AutoSyncEnabled: true, AutoSyncIntervalMinutes: 30}, c.TopicConfig())
	assert.Equal(t, SynologyState{SID: "S", DID: "D", Token: "T"}, c.SynologyState())
	gs := c.GoogleState()
	assert.Equal(t, "A", gs.AccessToken)
	assert.Equal(t, "R", gs.RefreshToken)
	assert.True(t, gs.Expiry.Equal(expiry))
	assert.Equal(t, "a@b.c", gs.Email)
}
