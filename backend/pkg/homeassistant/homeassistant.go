// Package homeassistant reads what widgets show from Home Assistant's REST API.
package homeassistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// maxAnswer bounds an answer: a large installation's list of states has some MB.
const maxAnswer = 32 << 20

var (
	ErrAddress  = errors.New("enter an address such as http://homeassistant.local:8123")
	ErrToken    = errors.New("Home Assistant refused the access token")
	ErrNotFound = errors.New("Home Assistant has no such entity")
	errEntity   = errors.New("not an entity ID")
)

var entityPattern = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)

// ValidEntity reports whether id looks like an entity ID, such as sensor.kitchen.
func ValidEntity(id string) bool { return len(id) <= 255 && entityPattern.MatchString(id) }

// Domain is the part of an entity ID before the dot.
func Domain(id string) string {
	domain, _, _ := strings.Cut(id, ".")
	return domain
}

// Client talks to one Home Assistant.
type Client struct {
	URL, Token string
}

// Do sends a request and returns the answer's status and body.
func (c *Client) Do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	base, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return 0, nil, ErrAddress
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base.String(), "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, ErrAddress
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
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
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err == nil && len(answer) > maxAnswer {
		err = errors.New("Home Assistant's answer is too large")
	}
	return resp.StatusCode, answer, err
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	return c.ok(c.Do(ctx, http.MethodGet, path, nil))
}

func (c *Client) ok(code int, answer []byte, err error) ([]byte, error) {
	switch {
	case err != nil:
		return nil, err
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, ErrToken
	case code == http.StatusNotFound:
		return nil, ErrNotFound
	case code != http.StatusOK:
		return nil, fmt.Errorf("Home Assistant answered HTTP %d", code)
	}
	return answer, nil
}

func decode[T any](answer []byte, err error) (T, error) {
	var out T
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(answer, &out); err != nil {
		return out, fmt.Errorf("Home Assistant's answer: %w", err)
	}
	return out, nil
}

// State is what an entity is now. Its attributes can hold access tokens (a
// camera's do), so they are never passed on whole.
type State struct {
	EntityID    string         `json:"entity_id"`
	State       string         `json:"state"`
	Attributes  map[string]any `json:"attributes"`
	LastChanged time.Time      `json:"last_changed"`
}

// Text is an attribute that is a text, or "".
func (s *State) Text(attribute string) string {
	text, _ := s.Attributes[attribute].(string)
	return text
}

// Name is what the entity is called.
func (s *State) Name() string {
	if name := s.Text("friendly_name"); name != "" {
		return name
	}
	return s.EntityID
}

// States are all entities.
func (c *Client) States(ctx context.Context) ([]State, error) {
	return decode[[]State](c.get(ctx, "/api/states"))
}

// State is one entity.
func (c *Client) State(ctx context.Context, id string) (State, error) {
	if !ValidEntity(id) {
		return State{}, errEntity
	}
	return decode[State](c.get(ctx, "/api/states/"+id))
}

// TimeZone is the one Home Assistant is set to, such as Europe/Berlin.
func (c *Client) TimeZone(ctx context.Context) (string, error) {
	config, err := decode[struct {
		TimeZone string `json:"time_zone"`
	}](c.get(ctx, "/api/config"))
	return config.TimeZone, err
}

// Point is a state an entity had from a time on.
type Point struct {
	State string    `json:"state"`
	At    time.Time `json:"last_changed"`
}

// History are the states of an entity since a time, the one it had then first.
func (c *Client) History(ctx context.Context, id string, from, to time.Time) ([]Point, error) {
	if !ValidEntity(id) {
		return nil, errEntity
	}
	query := url.Values{
		"filter_entity_id": {id}, "end_time": {to.Format(time.RFC3339)},
		"minimal_response": {""}, "no_attributes": {""}, "significant_changes_only": {"0"},
	}
	all, err := decode[[][]Point](c.get(ctx, "/api/history/period/"+url.PathEscape(from.Format(time.RFC3339))+"?"+query.Encode()))
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return all[0], nil
}

// EventTime is a time, or a day for an event that lasts all day.
type EventTime struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

// In is the time in a time zone; a day starts there at midnight.
func (e EventTime) In(zone *time.Location) (time.Time, error) {
	if e.DateTime != "" {
		at, err := time.Parse(time.RFC3339, e.DateTime)
		return at.In(zone), err
	}
	return time.ParseInLocation(time.DateOnly, e.Date, zone)
}

// Event is an event of a calendar entity.
type Event struct {
	Summary string    `json:"summary"`
	Start   EventTime `json:"start"`
	End     EventTime `json:"end"`
}

// Events are a calendar's events between two times.
func (c *Client) Events(ctx context.Context, id string, from, to time.Time) ([]Event, error) {
	if !ValidEntity(id) {
		return nil, errEntity
	}
	query := url.Values{"start": {from.Format(time.RFC3339)}, "end": {to.Format(time.RFC3339)}}
	return decode[[]Event](c.get(ctx, "/api/calendars/"+id+"?"+query.Encode()))
}

// Todo is an item on a to-do list.
type Todo struct {
	Summary string `json:"summary"`
	Status  string `json:"status"`
	Due     string `json:"due"` // a day or a time, or ""
}

// Todos are what is left to do on a list.
func (c *Client) Todos(ctx context.Context, id string) ([]Todo, error) {
	if !ValidEntity(id) {
		return nil, errEntity
	}
	body, err := json.Marshal(map[string]any{"entity_id": id, "status": []string{"needs_action"}})
	if err != nil {
		return nil, err
	}
	reply, err := decode[struct {
		Response map[string]struct{ Items []Todo } `json:"service_response"`
	}](c.ok(c.Do(ctx, http.MethodPost, "/api/services/todo/get_items?return_response", body)))
	if err != nil {
		return nil, err
	}
	list, ok := reply.Response[id]
	if !ok {
		return nil, ErrNotFound
	}
	return list.Items, nil
}

// Picture is what a camera sees, or an image entity shows, as a file.
func (c *Client) Picture(ctx context.Context, id string) ([]byte, error) {
	if !ValidEntity(id) {
		return nil, errEntity
	}
	proxy := "camera_proxy"
	if Domain(id) == "image" {
		proxy = "image_proxy"
	}
	return c.get(ctx, "/api/"+proxy+"/"+id)
}
