package weather

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWeatherCodeMapping(t *testing.T) {
	cases := []struct {
		code             int
		desc, icon, name string
	}{
		{0, "Clear", "", "clear_day"},
		{1, "Cloudy", "", "partly_cloudy_day"},
		{2, "Cloudy", "", "partly_cloudy_day"},
		{3, "Cloudy", "", "cloud"},
		{45, "Fog", "", "cloud"},
		{48, "Fog", "", "cloud"},
		{51, "Drizzle", "", "rainy"},
		{56, "Drizzle", "", "rainy"},
		{57, "Drizzle", "", "rainy"},
		{61, "Rain", "", "rainy"},
		{66, "Rain", "", "rainy"},
		{71, "Snow", "", "ac_unit"},
		{77, "Snow", "", "ac_unit"},
		{80, "Showers", "", "rainy"},
		{82, "Showers", "", "rainy"},
		{85, "Snow Showers", "", "ac_unit"},
		{86, "Snow Showers", "", "ac_unit"},
		{95, "Thunderstorm", "", "thunderstorm"},
		{99, "Thunderstorm", "", "thunderstorm"},
		{4, "Unknown", "", "clear_day"},
		{-1, "Unknown", "", "clear_day"},
		{100, "Unknown", "", "clear_day"},
	}
	for _, tc := range cases {
		w := CurrentWeather{WeatherCode: tc.code}
		assert.Equal(t, tc.desc, w.Description(), "code %d description", tc.code)
		assert.Equal(t, tc.icon, w.Icon(), "code %d icon", tc.code)
		assert.Equal(t, tc.name, w.IconName(), "code %d icon name", tc.code)
	}
}

func TestNewClientTargetsOpenMeteo(t *testing.T) {
	c := NewClient()
	assert.Equal(t, forecastEndpoint, c.endpoint)
	assert.NotNil(t, c.httpClient)
}

func TestGetWeatherRejectsMalformedJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"current_weather":`))
	}))
	defer ts.Close()
	c := &Client{httpClient: ts.Client(), endpoint: ts.URL}
	_, err := c.GetWeather("1", "2")
	require.Error(t, err)
}

func TestGetWeatherReportsTransportError(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	ts.Close()
	c := &Client{httpClient: &http.Client{}, endpoint: ts.URL}
	_, err := c.GetWeather("1", "2")
	require.Error(t, err)
}
