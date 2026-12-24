package btwake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Longer than the integration's own limit, whose answer says what happened
const homeAssistantTimeout = 40 * time.Second

var (
	ErrHomeAssistantAddress = errors.New("enter an address such as http://homeassistant.local:8123")
	ErrHomeAssistantToken   = errors.New("Home Assistant refused the access token")
	ErrHomeAssistantService = errors.New("Home Assistant cannot wake frames yet: install or update its ESP32 PhotoFrame integration and add a frame to it")
	ErrHomeAssistantOffline = errors.New("Home Assistant did not answer at this address")

	// errNotSent wraps failures after which another radio may be tried
	errNotSent = errors.New("Home Assistant sent no wake signal")
	// errNoService is errNotSent because the integration is missing or old
	errNoService = fmt.Errorf("%w: it has no wake service", errNotSent)
)

// HomeAssistant is a Home Assistant whose Bluetooth adapters and proxies can
// wake frames, through its ESP32 PhotoFrame integration.
type HomeAssistant struct {
	URL, Token string
}

// Waker wakes a frame through Home Assistant if one is set up, and through
// the server's own adapter (local) if it isn't or can't reach the frame. A
// signal that may have been sent is never repeated: on some boards a second
// press switches a running frame off.
func Waker(homeAssistant func() *HomeAssistant, local func(ctx context.Context, mac, mode string) error) func(ctx context.Context, mac, mode string) error {
	return func(ctx context.Context, mac, mode string) error {
		ha := homeAssistant()
		if ha == nil {
			return local(ctx, mac, mode)
		}
		haErr := ha.wake(ctx, mac, mode)
		if !errors.Is(haErr, errNotSent) || ctx.Err() != nil {
			return haErr
		}
		log.Printf("Bluetooth wake: trying the server's own adapter: %v", haErr)
		err := local(ctx, mac, mode)
		if errors.Is(err, ErrUnavailable) && errors.Is(haErr, ErrOutOfReach) {
			return ErrOutOfReach
		}
		// The others are about the module, which was reached
		if err != nil && errors.Is(haErr, errNoService) &&
			!errors.Is(err, ErrBusy) && !errors.Is(err, ErrConnected) && !errors.Is(err, ErrRelease) {
			return &noIntegrationError{err}
		}
		return err
	}
}

func (h *HomeAssistant) wake(ctx context.Context, mac, mode string) error {
	if !ValidTarget(mac, mode) {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, homeAssistantTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{"mac": mac, "mode": mode})
	if err != nil {
		return err
	}
	code, answer, err := h.request(ctx, http.MethodPost, "/api/services/esp32_photoframe/wake?return_response", body)
	if err != nil {
		var dial *net.OpError
		if errors.Is(err, ErrHomeAssistantAddress) || (errors.As(err, &dial) && dial.Op == "dial") {
			return fmt.Errorf("%w: %w", errNotSent, err)
		}
		return fmt.Errorf("asking Home Assistant: %w", err)
	}
	switch code {
	case http.StatusOK:
	case http.StatusBadRequest: // its answer for an unknown service
		return errNoService
	// Refused, or (from the supervisor) not running
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusBadGateway, http.StatusServiceUnavailable:
		return fmt.Errorf("%w: HTTP %d", errNotSent, code)
	default:
		return fmt.Errorf("Home Assistant answered HTTP %d", code)
	}
	var reply struct {
		Response struct{ Status, Error string } `json:"service_response"`
	}
	if err := json.Unmarshal(answer, &reply); err != nil {
		return fmt.Errorf("Home Assistant's answer: %w", err)
	}
	switch reply.Response.Status {
	case "sent":
		return nil
	case "busy":
		return ErrBusy
	case "unreachable":
		return fmt.Errorf("%w: %w: %s", errNotSent, ErrOutOfReach, reply.Response.Error)
	default:
		return fmt.Errorf("Home Assistant: %s", reply.Response.Error)
	}
}

// Check reports why Home Assistant can't be asked to wake frames, if so.
func (h *HomeAssistant) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	code, answer, err := h.request(ctx, http.MethodGet, "/api/services", nil)
	switch {
	case errors.Is(err, ErrHomeAssistantAddress):
		return ErrHomeAssistantAddress
	case err != nil:
		return fmt.Errorf("%w: %w", ErrHomeAssistantOffline, err)
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return ErrHomeAssistantToken
	}
	var domains []struct {
		Domain   string
		Services map[string]json.RawMessage
	}
	if code != http.StatusOK || json.Unmarshal(answer, &domains) != nil {
		return ErrHomeAssistantOffline
	}
	for _, d := range domains {
		if _, ok := d.Services["wake"]; ok && d.Domain == "esp32_photoframe" {
			return nil
		}
	}
	return ErrHomeAssistantService
}

func (h *HomeAssistant) request(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	base, err := url.Parse(strings.TrimSpace(h.URL))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return 0, nil, ErrHomeAssistantAddress
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base.String(), "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, ErrHomeAssistantAddress
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{
		// The token is for this address only
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, answer, err
}
