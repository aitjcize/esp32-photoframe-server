package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStatusURLFor(t *testing.T) {
	for image, want := range map[string]string{
		"http://nas:9607/image":                         "http://nas:9607/api/frame-status",
		" https://home.example/a/image/immich?token=x ": "https://home.example/a/api/frame-status",
		"http://nas/image/image":                        "http://nas/image/api/frame-status",
		"http://nas/photos":                             "",
		"/image":                                        "",
		"http://" + strings.Repeat("a", 240) + "/image": "",
	} {
		assert.Equal(t, want, statusURLFor(image), image)
	}
}

func TestNextStatusURL(t *testing.T) {
	ours := func(token string) bool { return token == "t" }
	cfg := func(schedules ...string) string {
		return `{"rotate_schedules":[` + strings.Join(schedules, ",") + `]}`
	}
	n := 0
	at := func(url, token string, manage bool) string {
		n++
		return fmt.Sprintf(`{"id":"%d","source":"url","url":%q,"access_token":%q,"manage_config":%v}`, n, url, token, manage)
	}
	nas := cfg(at("http://nas/image", "t", true))
	const nasStatus = "http://nas/api/frame-status"
	storage := cfg(`{"id":"s","source":"storage"}`)
	for name, tc := range map[string]struct {
		before, after, current string
		filled                 bool
		want                   string
		wantFilled             bool
	}{
		"filled in":                       {storage, nas, "", false, nasStatus, true},
		"cleared by the owner":            {nas, nas, "", true, "", true},
		"the owner's":                     {storage, nas, "http://x/y", false, "http://x/y", true},
		"another server's":                {storage, cfg(at("http://other/image", "o", true)), "", false, "", false},
		"not allowed to manage":           {storage, cfg(at("http://nas/image", "t", false)), "", false, "", false},
		"one there may not":               {storage, cfg(at("http://nas/image", "t", true), at("http://NAS/image/ai", "t", false)), "", false, "", false},
		"stays without schedules":         {nas, storage, nasStatus, true, nasStatus, true},
		"moves after storage":             {storage, cfg(at("https://home/image", "t", true)), nasStatus, true, "https://home/api/frame-status", true},
		"gives way after storage":         {storage, cfg(at("http://other/image", "o", true)), nasStatus, true, "", false},
		"another server's set on storage": {storage, cfg(at("http://other/image", "o", true)), "http://other/api/frame-status", true, "http://other/api/frame-status", true},
		"cleared on storage":              {storage, nas, "", true, "", true},
		"still used beside another":       {nas, cfg(at("http://nas/image", "t", false), at("http://other/image", "o", false)), nasStatus, true, nasStatus, true},
		"gives way to another server's":   {nas, cfg(at("http://other/image", "o", true)), nasStatus, true, "", false},
		"stays without permission":        {nas, cfg(at("http://nas/image", "t", false)), nasStatus, true, nasStatus, true},
		"the owner's stays":               {nas, storage, "http://x/y", true, "http://x/y", true},
		"gives way after a revoked token": {cfg(at("http://nas/image", "old", true)), cfg(at("http://other/image", "o", true)), nasStatus, true, "", false},
		"moves after one":                 {cfg(at("http://nas/image", "old", true)), cfg(at("https://home/image", "t", true)), nasStatus, true, "https://home/api/frame-status", true},
		"stays for another server's":      {cfg(at("http://nas/image", "o", true), at("http://home/image", "t", true)), cfg(at("http://nas/image", "o", true)), nasStatus, true, nasStatus, true},
		"token in the URL":                {storage, cfg(at("http://nas/image?token=t", "", true)), "", false, nasStatus, true},
		"moves with the schedule":         {nas, cfg(at("https://home/image", "t", true)), nasStatus, true, "https://home/api/frame-status", true},
		"stays for the other of two":      {nas, cfg(at("https://home/image", "t", true), at("http://nas/image", "t", true)), nasStatus, true, nasStatus, true},
	} {
		got, filled := NextStatusURL(tc.before, tc.after, tc.current, tc.filled, ours)
		assert.Equal(t, tc.want, got, name)
		assert.Equal(t, tc.wantFilled, filled, name)
	}
}

func TestValidStatusURL(t *testing.T) {
	for _, v := range []interface{}{"", "http://nas/x?k=1", "HTTPS://nas:9607"} {
		assert.True(t, ValidStatusURL(v), v)
	}
	for _, v := range []interface{}{nil, 1, "nas/x", "ftp://nas", "http://", "http:///x", "http://nas/a b", "http://nas/é", "http://é/x", "http://?x",
		"http://" + strings.Repeat("a", 249)} {
		assert.False(t, ValidStatusURL(v), v)
	}
}

func TestStatusURLFilled(t *testing.T) {
	const ours = `"rotate_schedules":[{"id":"a","source":"url","url":"http://nas/image","access_token":"t"}]`
	const storage = `"rotate_schedules":[{"id":"a","source":"storage"}]`
	for cfg, want := range map[string]bool{
		`{` + ours + `,"status_url":"http://x/y"}`:                     true,
		`{` + ours + `,"status_url":""}`:                               false,
		`{` + ours + `}`:                                               false,
		`{` + storage + `,"status_url":"http://x/y"}`:                  false,
		`{` + storage + `,"status_url":"http://nas/api/frame-status"}`: true,
	} {
		assert.Equal(t, want, StatusURLFilled(cfg), cfg)
	}
}
