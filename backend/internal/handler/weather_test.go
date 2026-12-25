package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

func TestWeatherPlaces(t *testing.T) {
	a := newTestApp(t)
	broken := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		if r.URL.Query().Get("name") != "São Paulo" {
			fmt.Fprint(w, `{"generationtime_ms":0.1}`)
			return
		}
		fmt.Fprint(w, `{"results":[{"name":"São Paulo","latitude":-23.5475,"longitude":-46.63611,
			"country":"Brazil","admin1":"São Paulo","population":10021295}]}`)
	}))
	t.Cleanup(api.Close)
	blockExternalHTTP(t, map[string]*httptest.Server{"geocoding-api.open-meteo.com": api})

	rec := a.admin(http.MethodGet, "/api/weather/places?q=S%C3%A3o+Paulo", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []weather.Place{{Name: "São Paulo", Region: "São Paulo", Country: "Brazil",
		Latitude: -23.5475, Longitude: -46.63611}}, decodeJSON[[]weather.Place](t, rec))

	rec = a.admin(http.MethodGet, "/api/weather/places?q=nowhere", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, "[]", rec.Body.String())

	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/weather/places?q=+", nil).Code)
	broken = true
	assert.Equal(t, http.StatusBadGateway, a.admin(http.MethodGet, "/api/weather/places?q=x", nil).Code)
}
