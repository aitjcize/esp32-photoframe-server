package photoframe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

func ValidChannel(channel string) bool {
	return channel == "stable" || channel == "dev"
}

type OTAStatus struct {
	Channel  string `json:"channel"`
	DeviceID string `json:"device_id"`
}

func (c *Client) otaRequest(method, path string, body []byte, result any) error {
	ip, err := c.resolveHost(c.host)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, fmt.Sprintf("http://%s/api/%s", ip, path), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Host = c.host
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// A redirect must never retarget a queued change, even on an open frame.
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return newStatusError(resp)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(result)
}

// FetchOTAStatus returns an empty channel for firmware without a selector.
func (c *Client) FetchOTAStatus() (OTAStatus, error) {
	var status OTAStatus
	err := c.otaRequest(http.MethodGet, "ota/status", nil, &status)
	if err != nil || !ValidChannel(status.Channel) {
		return OTAStatus{}, err
	}
	if status.DeviceID == "" {
		// Early channel builds only report the identity in system-info.
		var info struct {
			DeviceID string `json:"device_id"`
		}
		if err := c.otaRequest(http.MethodGet, "system-info", nil, &info); err != nil {
			return OTAStatus{}, err
		}
		status.DeviceID = info.DeviceID
	}
	if status.DeviceID == "" {
		return OTAStatus{}, errors.New("missing frame identity")
	}
	return status, nil
}

func (c *Client) SetOTAChannel(channel string) error {
	if !ValidChannel(channel) {
		return errors.New("invalid OTA channel")
	}
	body, _ := json.Marshal(map[string]string{"channel": channel})
	var reply struct {
		Status string `json:"status"`
	}
	if err := c.otaRequest(http.MethodPut, "ota/channel", body, &reply); err != nil {
		return err
	}
	if reply.Status != "success" {
		return errors.New("frame did not confirm OTA channel")
	}
	return nil
}
