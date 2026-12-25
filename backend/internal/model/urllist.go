package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// URLList is a list of web addresses, stored as a JSON array.
type URLList []string

// MarshalJSON writes [] for a list without any, never null.
func (l URLList) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(l))
}

func (l URLList) Value() (driver.Value, error) {
	b, err := l.MarshalJSON()
	return string(b), err
}

func (l *URLList) Scan(v interface{}) error {
	var raw []byte
	switch v := v.(type) {
	case nil:
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return fmt.Errorf("a list of addresses can't be read from %T", v)
	}
	*l = nil
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(l))
}

// CheckedURLs is raw trimmed, without blanks and repeats. Anything but an
// http:// or https:// address is an error.
func CheckedURLs(raw []string) (URLList, error) {
	out := URLList{}
	seen := map[string]bool{}
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" || seen[r] {
			continue
		}
		u, err := url.Parse(r)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("%q is not an http:// or https:// address", r)
		}
		seen[r] = true
		out = append(out, r)
	}
	return out, nil
}
