package widget

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/go-rod/rod/lib/proto"
)

const browserIdleTimeout = time.Minute

// maxScenes is how many pictures are drawn at once, each with a browser page
// for every widget.
const maxScenes = 2

// browser is a headless Chrome without a network. It is launched for the
// first picture and closed after a minute without one, to save memory.
type browser struct {
	mu     sync.Mutex
	chrome *chrome
	using  int
	silent int // Checks in a row it didn't answer
	idle   *time.Timer
	// scenes limits those drawn at once
	scenes chan struct{}
}

func newBrowser() *browser { return &browser{scenes: make(chan struct{}, maxScenes)} }

// environment is what Chrome gets of the server's: not its tokens.
func environment(all []string) []string {
	var out []string
	for _, entry := range all {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "PATH", "HOME", "TMPDIR", "TZ", "LANG", "USER", "LD_LIBRARY_PATH":
			out = append(out, entry)
		default:
			for _, prefix := range []string{"LC_", "XDG_", "FONTCONFIG_"} {
				if strings.HasPrefix(name, prefix) {
					out = append(out, entry)
				}
			}
		}
	}
	return out
}

// chrome is a running Chrome.
type chrome struct {
	rod      *rod.Browser
	launcher *launcher.Launcher
}

// stop closes it, also when it no longer answers, and removes its files.
func (c *chrome) stop() {
	_ = c.rod.Timeout(5 * time.Second).Close()
	c.remove()
}

func (c *chrome) remove() {
	// What is left of it after a second. Not launcher.Cleanup, which can wait
	// forever for its output to end.
	c.launcher.Kill()
	files := c.launcher.Get(flags.UserDataDir)
	for range 20 {
		if os.RemoveAll(files) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond) // It was still writing
	}
	log.Printf("Could not remove Chrome's files in %s", files)
}

func launch() (*chrome, error) {
	path, found := launcher.LookPath()
	if !found {
		return nil, fmt.Errorf("chromium/chrome not found")
	}
	log.Println("Launching headless Chrome for renderer...")
	l := launcher.New().Bin(path).
		Headless(true).
		Env(environment(os.Environ())...).
		Set("no-sandbox", "").
		Set("disable-gpu", "").
		Set("disable-dev-shm-usage", "").
		// No way out for a widget: a proxy that isn't there, also for this
		// machine's own addresses, no names, and no WebRTC around it
		Set("proxy-server", "127.0.0.1:9").
		Set("proxy-bypass-list", "<-loopback>").
		Set("host-resolver-rules", "MAP * ~NOTFOUND").
		Set("webrtc-ip-handling-policy", "disable_non_proxied_udp")
	u, err := l.Launch()
	if err != nil {
		return nil, fmt.Errorf("failed to launch browser: %w", err)
	}
	b := rod.New().ControlURL(u)
	if err := b.Connect(); err != nil {
		(&chrome{b, l}).remove() // There is no connection to close it over
		return nil, fmt.Errorf("failed to connect to browser: %w", err)
	}
	return &chrome{b, l}, nil
}

// gone tells from its answer whether it has to be replaced: it crashed, or it
// is frozen. While another picture uses it, it may only be busy.
func (b *browser) gone(err error) bool {
	if err == nil {
		b.silent = 0
		return false
	}
	b.silent++
	if errors.Is(err, context.DeadlineExceeded) && b.using > 0 && b.silent < 3 {
		return false
	}
	return true
}

// use returns the browser, launching it if needed. Call done after.
func (b *browser) use() (r *rod.Browser, done func(), err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.chrome != nil {
		_, err := (proto.BrowserGetVersion{}).Call(b.chrome.rod.Timeout(5 * time.Second))
		if b.gone(err) {
			log.Printf("Headless Chrome is gone, starting another: %v", err)
			go b.chrome.stop()
			b.chrome = nil
		}
	}
	if b.chrome == nil {
		b.silent = 0
		if b.chrome, err = launch(); err != nil {
			return nil, nil, err
		}
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	b.using++
	return b.chrome.rod, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.using--; b.using == 0 {
			b.idle = time.AfterFunc(browserIdleTimeout, b.closeIdle)
		}
	}, nil
}

func (b *browser) closeIdle() {
	b.mu.Lock()
	var old *chrome
	if b.using == 0 {
		old, b.chrome = b.chrome, nil
	}
	b.mu.Unlock()
	if old != nil {
		log.Println("Closing headless Chrome to free memory")
		old.stop()
	}
}

func (b *browser) Close() {
	b.mu.Lock()
	if b.idle != nil {
		b.idle.Stop()
	}
	old := b.chrome
	b.chrome = nil
	b.mu.Unlock()
	if old != nil {
		old.stop()
	}
}

// session is a browser of its own within r: its pages share nothing with
// others, and are closed with it however stuck they are.
func session(ctx context.Context, r *rod.Browser) (*rod.Browser, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// Not cut short with ctx: the page would be there, and nobody to close it
	own, err := r.Timeout(10 * time.Second).Incognito()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create page: %w", err)
	}
	return own.Context(ctx), func() {
		if err := own.Context(context.Background()).Timeout(5 * time.Second).Close(); err != nil {
			log.Printf("Closing a page: %v", err)
		}
	}, nil
}

// open is a new page in a session.
func open(own *rod.Browser, width, height int) (*rod.Page, error) {
	// In a window of its own: Chrome draws only the tab in front, and waits
	// forever for a picture of one behind it
	page, err := own.Page(proto.TargetCreateTarget{NewWindow: true})
	if err == nil {
		err = page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: width, Height: height, DeviceScaleFactor: 1})
	}
	if err == nil {
		// Nor is a picture decoded in a window that isn't in front. This has
		// each think it is.
		err = proto.EmulationSetFocusEmulationEnabled{Enabled: true}.Call(page)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to create page: %w", err)
	}
	return page, nil
}
