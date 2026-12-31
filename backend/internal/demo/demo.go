// Package demo makes the server one that strangers may sign in to, for the app
// stores' reviewers: it connects to its own pretend frames and to nothing a
// visitor names, and refuses what would lock out the next visitor. Changes
// last until it restarts; demo/README.md has the rest.
package demo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

const (
	// Username is the account the demo is signed in to with.
	Username = "demo"
	// SeedURL stands for this server's address in the made-up frames'
	// schedules until the address is known.
	SeedURL = "https://demo.invalid"
	// maxBody is the largest request: a phone's photo, but no pile of them.
	maxBody = 20 << 20
	// Frames that are up are seen anew this often, well within
	// model.FrameSilentAfter.
	seenEvery = time.Minute
	refusal   = "This is a demo server, where this can't be used."
)

// Config is what makes a server a demo.
type Config struct {
	Password string
	// URL is where this server is reached, without a slash at the end.
	URL string
	// Frames are the addresses of those that are up, by their host. The
	// others listed sleep.
	Frames map[string]string
}

// FromEnv is the demo's configuration, nil for any other server.
func FromEnv() (*Config, error) {
	password := os.Getenv("DEMO_PASSWORD")
	if password == "" {
		return nil, nil
	}
	c := &Config{Password: password, URL: strings.TrimRight(os.Getenv("DEMO_URL"), "/"), Frames: map[string]string{}}
	for _, pair := range strings.Split(os.Getenv("DEMO_FRAMES"), ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		host, addr, ok := strings.Cut(pair, "=")
		if !ok || host == "" || addr == "" {
			return nil, fmt.Errorf("DEMO_FRAMES: %q is not host=address", pair)
		}
		c.Frames[host] = addr
	}
	return c, nil
}

// Prepare gets the database ready before the server is built on it, and closes
// the ways out to addresses that visitors can choose.
func (c *Config) Prepare(db *gorm.DB) error {
	if err := c.account(db); err != nil {
		return err
	}
	photoframe.Only = c.Frames
	imageops.Download.Transport = noTransport{}

	// Each start signs with a key of its own: the prepared one is in the image
	if err := db.Where("key = ?", "jwt_secret").Delete(&model.Setting{}).Error; err != nil {
		return err
	}
	if err := db.Where("1 = 1").Delete(&model.UserSession{}).Error; err != nil {
		return err
	}
	return c.freshen(db)
}

// account sets the demo account's password. It refuses a server that has
// another account: somebody's real one, whose password it would change.
func (c *Config) account(db *gorm.DB) error {
	var users []model.User
	if err := db.Find(&users).Error; err != nil {
		return err
	}
	if len(users) > 1 || (len(users) == 1 && users[0].Username != Username) {
		return errors.New("DEMO_PASSWORD is set, but this server is in use: a demo needs a database of its own")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		return db.Create(&model.User{Username: Username, Password: string(hash)}).Error
	}
	return db.Model(&users[0]).Update("password", string(hash)).Error
}

// freshen has the frames as they would be now, and not when they were made up.
func (c *Config) freshen(db *gorm.DB) error {
	var devices []model.Device
	if err := db.Find(&devices).Error; err != nil {
		return err
	}
	now := time.Now()
	for i, d := range devices {
		state, seen := model.FrameOffline, now.Add(-time.Duration(2+i)*time.Hour)
		if _, up := c.Frames[d.Host]; up {
			state, seen = model.FrameOnline, now
		}
		// UpdateColumns: these are no edits of the owner's
		err := db.Model(&model.Device{}).Where("id = ?", d.ID).UpdateColumns(map[string]any{
			"reported_state":      state,
			"seen_at":             seen,
			"battery_level":       95 - 13*(i%6),
			"battery_reported_at": seen,
			"device_config":       strings.ReplaceAll(d.DeviceConfig, SeedURL, c.URL),
			"frame_config":        strings.ReplaceAll(d.FrameConfig, SeedURL, c.URL),
		}).Error
		if err != nil {
			return err
		}
	}
	// A schedule keeps its photos while its URL is the one it was bound at
	return db.Model(&model.DeviceScheduleBinding{}).Where("url <> ''").
		Update("url", gorm.Expr("REPLACE(url, ?, ?)", SeedURL, c.URL)).Error
}

// Pictures dates what each frame shows to when it was last seen.
func Pictures(db *gorm.DB, pictures *service.FramePictures) {
	var devices []model.Device
	if err := db.Find(&devices).Error; err != nil {
		log.Printf("demo: %v", err)
		return
	}
	for _, d := range devices {
		if d.SeenAt == nil {
			continue
		}
		for _, path := range []string{pictures.Path(d.ID), pictures.PhotoPath(d.ID)} {
			if err := os.Chtimes(path, *d.SeenAt, *d.SeenAt); err != nil && !os.IsNotExist(err) {
				log.Printf("demo: %v", err)
			}
		}
	}
}

// changes are the routes a visitor may change things with. A new route is
// refused until it is listed: it has to be safe with strangers first.
var changes = map[string]bool{
	"POST /api/auth/login":          true,
	"POST /api/auth/refresh":        true,
	"POST /api/auth/tokens":         true,
	"PUT /api/auth/tokens/:id":      true,
	"DELETE /api/auth/tokens/:id":   true,
	"DELETE /api/auth/sessions/:id": true,

	"POST /api/devices":                          true,
	"PUT /api/devices/:id":                       true,
	"DELETE /api/devices/:id":                    true,
	"POST /api/devices/:id/push":                 true,
	"POST /api/devices/:id/refresh":              true,
	"PUT /api/devices/:id/config":                true,
	"PUT /api/devices/:id/ota/channel":           true,
	"DELETE /api/devices/:id/ota/channel":        true,
	"PUT /api/devices/:id/albums":                true,
	"PUT /api/devices/:id/schedules/:sid":        true,
	"PUT /api/devices/:id/schedules/:sid/albums": true,
	"POST /api/pages":                            true,
	"PUT /api/pages/:id":                         true,
	"DELETE /api/pages/:id":                      true,

	"POST /api/layout-preview": true,
	"POST /api/crop-position":  true,

	"POST /api/gallery/upload":          true,
	"DELETE /api/gallery/photos/:id":    true,
	"DELETE /api/gallery/photos":        true,
	"POST /api/gallery/photos/delete":   true,
	"PUT /api/gallery/photos/album":     true,
	"PUT /api/gallery/photos/:id/album": true,
	"POST /api/gallery/albums":          true,
	"PUT /api/gallery/albums/:id":       true,
	"DELETE /api/gallery/albums/:id":    true,
}

// Changes lists the routes a visitor may change things with, as "METHOD path".
func Changes() []string { return slices.Sorted(maps.Keys(changes)) }

const (
	frameRoute     = "/api/devices/:id/frame/*"
	googleCallback = "/api/auth/google/callback"
)

// frameRefused would take a frame away from the next visitor.
var frameRefused = map[string]bool{
	"/api/sleep":          true,
	"/api/factory-reset":  true,
	"/api/format-storage": true,
	"/api/wifi/mode":      true,
	"/api/ota/update":     true,
	"/api/ota/upload":     true,
}

// allowed reports whether a visitor may use a route, path being the request's.
func allowed(method, route, path string) bool {
	if route == frameRoute {
		_, target, _ := strings.Cut(path, "/frame")
		return !frameRefused[target]
	}
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		return route != googleCallback
	}
	return changes[method+" "+route]
}

// Protect refuses on e what a visitor may not do, and keeps the frames that
// are up from going quiet.
func (c *Config) Protect(e *echo.Echo, db *gorm.DB) {
	var mu sync.Mutex
	seen := time.Now()
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(ec echo.Context) error {
			r := ec.Request()
			if !allowed(r.Method, ec.Path(), r.URL.Path) {
				return ec.JSON(http.StatusForbidden, map[string]string{"error": refusal})
			}
			if r.ContentLength > maxBody {
				return ec.JSON(http.StatusRequestEntityTooLarge, map[string]string{"error": "This is more than the demo server takes at once."})
			}
			r.Body = http.MaxBytesReader(ec.Response(), r.Body, maxBody)

			if ec.Path() == frameRoute && setsPassword(r) {
				return ec.JSON(http.StatusForbidden, map[string]string{"error": refusal})
			}

			mu.Lock()
			due := time.Since(seen) >= seenEvery
			if due {
				seen = time.Now()
			}
			mu.Unlock()
			if due {
				if err := db.Model(&model.Device{}).Where("reported_state = ?", model.FrameOnline).
					UpdateColumn("seen_at", time.Now()).Error; err != nil {
					log.Printf("demo: %v", err)
				}
			}
			return next(ec)
		}
	})
}

// setsPassword reports whether a request passed on to a frame has a password for
// it, which would lock out the next visitor. It leaves the body to be read again.
func setsPassword(r *http.Request) bool {
	if !strings.HasSuffix(r.URL.Path, "/frame/api/config") || r.Body == nil {
		return false
	}
	body, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), failing{err}))
	var config map[string]json.RawMessage
	if json.Unmarshal(body, &config) != nil {
		return false
	}
	for name := range config {
		// The firmware reads names in any case
		if strings.EqualFold(name, "http_password") {
			return true
		}
	}
	return false
}

// failing ends a body the way it ended when it was first read.
type failing struct{ err error }

func (f failing) Read([]byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return 0, io.EOF
}

// noTransport refuses every request.
type noTransport struct{}

func (noTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		r.Body.Close()
	}
	return nil, errors.New("the demo server doesn't fetch from other addresses")
}
