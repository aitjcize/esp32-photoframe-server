package weather

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const placesEndpoint = "https://geocoding-api.open-meteo.com/v1/search"

// Place is somewhere the forecast can be for.
type Place struct {
	Name string `json:"name"`
	// The state or province, if known
	Region    string  `json:"region"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"lat"`
	Longitude float64 `json:"lon"`
}

// Places are the towns called something like query, the likeliest first.
func (c *Client) Places(query string) ([]Place, error) {
	client := *c.httpClient
	client.Timeout = 10 * time.Second
	resp, err := client.Get(placesEndpoint + "?" + url.Values{
		"name": {query}, "count": {"10"}, "format": {"json"},
	}.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the place search answered with status %d", resp.StatusCode)
	}
	var found struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&found); err != nil {
		return nil, err
	}
	places := make([]Place, 0, len(found.Results))
	for _, r := range found.Results {
		places = append(places, Place{Name: r.Name, Region: r.Admin1, Country: r.Country,
			Latitude: r.Latitude, Longitude: r.Longitude})
	}
	return places, nil
}
