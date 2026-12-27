package service

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

// FrameStatusRoute is where frames report their status (status_url).
const FrameStatusRoute = "/api/frame-status"

// StatusURLKey is the frame's setting for where it reports its status.
const StatusURLKey = "status_url"

const statusURLMaxLen = 255

var imagePath = regexp.MustCompile(`^(.*)/image(?:/[^/]*)?$`)

// statusURLFor is the status URL next to an image URL of this server: at the
// address the frame reaches it by.
func statusURLFor(imageURL string) string {
	u, err := url.Parse(strings.TrimSpace(imageURL))
	if err != nil || u.Host == "" {
		return ""
	}
	m := imagePath.FindStringSubmatch(u.Path)
	if m == nil {
		return ""
	}
	s := (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: m[1] + FrameStatusRoute}).String()
	if len(s) > statusURLMaxLen {
		return ""
	}
	return s
}

var validStatusURL = regexp.MustCompile(`(?i)^(https?://[!-"$-.0->@-~][!-~]*)?$`)

// ValidStatusURL reports whether the frame takes v as its status_url. It
// refuses the setting otherwise, each time it is sent.
func ValidStatusURL(v interface{}) bool {
	s, ok := v.(string)
	return ok && len(s) <= statusURLMaxLen && validStatusURL.MatchString(s)
}

// IsFrameStatusURL reports whether a frame's status_url leads to a PhotoFrame
// server.
func IsFrameStatusURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && strings.HasSuffix(u.Path, FrameStatusRoute)
}

func origin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// statusURLs are this server's status URLs for the schedules of a config that
// fetch from it. With managed, only at addresses that may manage the frame:
// as on the frame, all schedules there have manage_config on.
func statusURLs(configRaw string, ours func(token string) bool, managed bool) []string {
	refused := map[string]bool{}
	sources, _ := scheduleSources(configRaw)
	for _, s := range sources {
		if s.Source == "url" && !s.ManageConfig {
			refused[origin(s.URL)] = true
		}
	}
	var out []string
	for _, u := range ServerScheduleURLs(configRaw, ours) {
		if managed && refused[origin(u)] {
			continue
		}
		if s := statusURLFor(u); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// NextStatusURL decides the status_url of a frame whose config changes from
// before to after, in which it is current. Once a schedule uses this server,
// which may manage the frame, it gets this server's; only once (filled), so
// that the owner can clear it. This server's moves with the schedules it came
// from, and stays without any, as the frame is still listed here; it goes when
// another server's replace them. Anyone else's stays.
func NextStatusURL(before, after, current string, filled bool, ours func(token string) bool) (next string, nowFilled bool) {
	in := func(list []string) bool {
		for _, u := range list {
			if u == current {
				return true
			}
		}
		return false
	}
	any := func(string) bool { return true }
	another := func(token string) bool { return !ours(token) }
	had, urls := statusURLs(before, any, false), statusURLs(after, ours, true)
	// Also when the token it came with was revoked since, or while the frame
	// rotated from its storage alone
	was := in(statusURLs(before, ours, false)) ||
		filled && !in(statusURLs(after, any, false)) &&
			(in(had) || len(had) == 0 && IsFrameStatusURL(current))
	if len(urls) == 0 {
		if was && len(statusURLs(after, ours, false)) == 0 && len(statusURLs(after, another, false)) > 0 {
			return "", false
		}
		return current, filled
	}
	if current == "" {
		if filled {
			return "", true
		}
		return urls[0], true
	}
	if !in(urls) && was {
		return urls[0], true
	}
	return current, true
}

// StatusURLOf is the status_url in a frame's config; false when it has none,
// not even an empty one.
func StatusURLOf(configRaw string) (string, bool) {
	var cfg struct {
		URL *string `json:"status_url"`
	}
	if json.Unmarshal([]byte(configRaw), &cfg) != nil || cfg.URL == nil {
		return "", false
	}
	return *cfg.URL, true
}

// StatusURLFilled reports whether a config read from the frame has a
// status_url in place of this server's, so that clearing it later holds. If
// not, whether it was filled in stays as it was.
func StatusURLFilled(configRaw string) bool {
	u, _ := StatusURLOf(configRaw)
	if u == "" {
		return false
	}
	if IsFrameStatusURL(u) {
		return true
	}
	sources, _ := scheduleSources(configRaw)
	for _, s := range sources {
		if s.mayFetchHere() {
			return true
		}
	}
	return false
}
