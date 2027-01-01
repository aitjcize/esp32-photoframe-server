package widget

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/go-rod/rod/lib/proto"
)

const (
	browserIdleTimeout = time.Minute
	startLimit         = 30 * time.Second
)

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
	// private are the files and folders Chrome must not get at
	private []string
	// noSandbox: it only starts without one here
	noSandbox bool
}

func newBrowser(private []string) *browser {
	return &browser{scenes: make(chan struct{}, maxScenes), private: private}
}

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

// way is how Chrome is started.
type way struct {
	apart   bool // As a user of its own
	sandbox bool // With Chrome's own sandbox around each page
}

func (w way) String() string {
	user, sandbox := "as the server's user", "without its sandbox"
	if w.apart {
		user = "as a user of its own"
	}
	if w.sandbox {
		sandbox = "with its sandbox"
	}
	return user + ", " + sandbox
}

// ways are those to try, the safest first. Only root can start it as another
// user, and its sandbox needs rights that Docker gives to few containers.
func ways(system string, user int) []way {
	if system != "linux" || user != 0 {
		return []way{{}}
	}
	return []way{{apart: true, sandbox: true}, {apart: true}, {}}
}

// chrome is a running Chrome.
type chrome struct {
	rod   *rod.Browser
	pid   int
	ended chan struct{} // Closed once it is gone
	files string
	way   way
	// open tells why it could get at the server's data, if it could
	open error
}

// stop closes it, also when it no longer answers, and removes its files.
func (c *chrome) stop() {
	_ = c.rod.Timeout(5 * time.Second).Close()
	c.remove()
}

// kill ends it and what it started. Not once it is gone: another process may
// have its number by then.
func (c *chrome) kill() {
	select {
	case <-c.ended:
	default:
		_ = syscall.Kill(-c.pid, syscall.SIGKILL)
	}
}

func (c *chrome) remove() {
	c.kill()
	for range 30 {
		if os.RemoveAll(c.files) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond) // It was still writing
	}
	log.Printf("Could not remove Chrome's files in %s", c.files)
}

// pipe is how the server and Chrome talk: nobody else can, as they could over
// a port, and Chrome ends when the server does.
type pipe struct {
	in  *bufio.Reader
	out io.Writer
}

func (p pipe) Send(message []byte) error {
	_, err := p.out.Write(append(slices.Clip(message), 0))
	return err
}

func (p pipe) Read() ([]byte, error) {
	message, err := p.in.ReadBytes(0)
	if err != nil {
		return nil, err
	}
	return message[:len(message)-1], nil
}

// arguments are those Chrome is started with.
func arguments(w way, files string) []string {
	l := launcher.New().
		Headless(true).
		UserDataDir(filepath.Join(files, "profile")).
		Delete(flags.RemoteDebuggingPort).
		Set("remote-debugging-pipe").
		Set("disable-gpu").
		Set("disable-dev-shm-usage").
		// No way out for a widget: a proxy that isn't there, also for this
		// machine's own addresses, no names, and no WebRTC around it
		Set("proxy-server", "127.0.0.1:9").
		Set("proxy-bypass-list", "<-loopback>").
		Set("host-resolver-rules", "MAP * ~NOTFOUND").
		Set("webrtc-ip-handling-policy", "disable_non_proxied_udp").
		NoSandbox(!w.sandbox)
	return l.FormatArgs()
}

// start has Chrome running, and able to open a page.
func start(program string, w way) (*chrome, error) {
	files, err := os.MkdirTemp("", "photoframe-chrome-*")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(program, arguments(w, files)...)
	cmd.Env = environment(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if w.apart {
		asStranger(cmd)
		// It can't use the server's
		cmd.Dir = files
		cmd.Env = append(slices.DeleteFunc(cmd.Env, func(entry string) bool {
			name, _, _ := strings.Cut(entry, "=")
			return name == "HOME" || name == "TMPDIR" || name == "USER" || strings.HasPrefix(name, "XDG_")
		}), "HOME="+files, "TMPDIR="+files)
		if err := os.Chown(files, strangerID, strangerID); err != nil {
			os.RemoveAll(files)
			return nil, err
		}
	}
	toChrome, ours, err := os.Pipe()
	if err != nil {
		os.RemoveAll(files)
		return nil, err
	}
	answers, fromChrome, err := os.Pipe()
	if err != nil {
		toChrome.Close()
		ours.Close()
		os.RemoveAll(files)
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{toChrome, fromChrome} // 3 and 4, as it expects
	var said words
	cmd.Stderr = &said
	cmd.WaitDelay = time.Second
	if w.apart {
		err = startPlain(cmd)
	} else {
		err = cmd.Start()
	}
	toChrome.Close()
	fromChrome.Close()
	if err != nil {
		ours.Close()
		answers.Close()
		os.RemoveAll(files)
		return nil, err
	}
	c := &chrome{pid: cmd.Process.Pid, ended: make(chan struct{}), files: files, way: w}
	go func() {
		_ = cmd.Wait()
		// What it leaves behind, while the number is still theirs
		_ = syscall.Kill(-c.pid, syscall.SIGKILL)
		close(c.ended)
		ours.Close()
		answers.Close()
	}()
	late := time.AfterFunc(startLimit, c.kill)
	c.rod = rod.New().Client(cdp.New().Start(pipe{bufio.NewReader(answers), ours}))
	err = c.rod.Connect()
	if err == nil {
		// One without rights for its sandbox can answer, and then draw nothing
		var page *rod.Page
		if page, err = c.rod.Page(proto.TargetCreateTarget{}); err == nil {
			_, err = page.Eval(`() => 1`)
			_ = page.Close()
		}
	}
	if !late.Stop() && err == nil {
		err = fmt.Errorf("took too long")
	}
	if err != nil {
		c.remove()
		<-c.ended
		return nil, fmt.Errorf("%w: %s", err, said.String())
	}
	return c, nil
}

// words keeps the first of what Chrome says, for when it doesn't start.
type words struct {
	mu   sync.Mutex
	text []byte
}

func (t *words) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, p[:min(len(p), 4<<10-len(t.text))]...)
	return len(p), nil
}

func (t *words) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.text))
}

// launch starts Chrome in the safest way that works here.
func (b *browser) launch() (*chrome, error) {
	path, found := launcher.LookPath()
	if !found {
		return nil, fmt.Errorf("chromium/chrome not found")
	}
	var failed error
	sandboxFailed := false
	for _, w := range ways(runtime.GOOS, os.Geteuid()) {
		if w.sandbox && b.noSandbox {
			continue
		}
		c, err := start(path, w)
		if err != nil {
			log.Printf("Headless Chrome doesn't start %s: %.400s", w, err)
			failed = err
			sandboxFailed = sandboxFailed || w.sandbox
			continue
		}
		// Only its sandbox is the difference. Trying that again takes a while.
		b.noSandbox = b.noSandbox || w.apart && sandboxFailed
		if !w.apart {
			c.open = fmt.Errorf("the browser runs as the server's user")
		} else {
			c.open = keepOut(b.private)
		}
		log.Printf("Headless Chrome runs %s", w)
		if c.open != nil {
			log.Printf("Only the server's own widgets can be drawn: %v", c.open)
		}
		return c, nil
	}
	return nil, fmt.Errorf("failed to launch browser: %w", failed)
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
func (b *browser) use() (c *chrome, done func(), err error) {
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
		if b.chrome, err = b.launch(); err != nil {
			return nil, nil, err
		}
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	b.using++
	return b.chrome, func() {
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
