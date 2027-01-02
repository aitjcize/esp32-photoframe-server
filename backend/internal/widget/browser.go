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
	// After a preview: the next one follows when the user has thought about it
	previewIdleTimeout = 5 * time.Minute
	startLimit         = 30 * time.Second
	// For a page with five widgets. Each takes 16 MB.
	sparePages = 6
)

// maxScenes is how many pictures are drawn at once, each with a browser page
// for every widget.
const maxScenes = 2

// browser is a headless Chrome without a network. It is launched for the
// first picture and closed after a while without one, to save memory.
type browser struct {
	mu     sync.Mutex
	chrome *chrome
	using  int
	silent int // Checks in a row it didn't answer
	idle   *time.Timer
	// previewed is when the last preview was drawn
	previewed time.Time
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

	mu    sync.Mutex
	spare []*spares // For the next pictures, one each
}

// spares are pages there before they are needed, in a session of their own:
// opening one takes longer than drawing a widget. One picture has them at a
// time and hands them back.
type spares struct {
	own   *rod.Browser
	leave func()
	pages chan opened

	mu   sync.Mutex
	owed int // Those in pages, and to come
	used []*rod.Page
	bad  bool // Not to be used again
}

type opened struct {
	page *rod.Page
	err  error
}

// open opens more pages. It isn't cut short with a picture, see close. The
// caller counts them.
func (s *spares) open(count int) {
	go func() {
		for range count {
			page, err := blank(s.own)
			s.pages <- opened{page, err}
		}
	}()
}

// next is a page for a picture: one opened before, if there is any.
func (s *spares) next(ctx context.Context, width, height int) (*rod.Page, error) {
	for tries := 1; ; tries++ {
		s.mu.Lock()
		if s.owed > 0 {
			s.owed--
		} else {
			s.open(1) // For this one, or another that waits
		}
		s.mu.Unlock()
		var got opened
		select {
		case got = <-s.pages:
		case <-ctx.Done():
			s.mu.Lock()
			s.owed++ // It is still to come
			s.mu.Unlock()
			return nil, ctx.Err()
		}
		if got.err == nil {
			got.err = resize(got.page.Context(ctx).Timeout(5*time.Second), width, height)
		}
		s.mu.Lock()
		if got.page != nil {
			s.used = append(s.used, got.page)
		}
		s.bad = s.bad || got.err != nil
		s.mu.Unlock()
		if got.err == nil {
			return got.page.Context(ctx), nil
		}
		// Those opened before can have crashed since
		if tries > sparePages || ctx.Err() != nil {
			return nil, got.err
		}
	}
}

// clear empties the pages a picture used for the next one, or closes those that
// are too many. It tells whether the set can still be used.
func (s *spares) clear() bool {
	s.mu.Lock()
	used := s.used
	s.used = nil
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, page := range used {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.mu.Lock()
			keep := !s.bad && s.owed < sparePages
			if keep {
				s.owed++
			}
			s.mu.Unlock()
			var err error
			if keep {
				err = empty(page.Timeout(5 * time.Second))
				s.pages <- opened{page, err}
			} else {
				_, err = proto.TargetCloseTarget{TargetID: page.TargetID}.Call(s.own.Timeout(5 * time.Second))
			}
			if err != nil {
				s.mu.Lock()
				s.bad = true
				s.mu.Unlock()
			}
		}()
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.bad
}

// empty leaves nothing on a page of what was drawn there. A new document also
// has new scripts.
func empty(page *rod.Page) error {
	done := page.EachEvent(func(e *proto.PageFrameNavigated) bool { return e.Frame.ID == page.FrameID })
	if err := page.Navigate("about:blank"); err != nil {
		return err
	}
	done() // Or it could still replace the next picture
	if err := page.GetContext().Err(); err != nil {
		return err
	}
	return proto.EmulationSetDefaultBackgroundColorOverride{}.Call(page)
}

// close ends the session, not while a page is being opened in it: Chrome never
// answers that then, and all other pages wait for it.
func (s *spares) close() {
	s.mu.Lock()
	owed := s.owed
	s.owed = 0
	s.mu.Unlock()
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for range owed {
			<-s.pages
		}
		s.leave()
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second): // It goes on without us
	}
}

func (c *chrome) newSpares() (s *spares, err error) {
	s = &spares{pages: make(chan opened, sparePages)}
	if s.own, s.leave, err = session(context.Background(), c.rod); err != nil {
		return nil, err
	}
	return s, nil
}

// fill opens as many as are missing.
func (s *spares) fill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if count := sparePages - s.owed; count > 0 {
		s.owed += count
		s.open(count)
	}
}

// fullest takes the set with the most pages, if there is any. Call it with the
// lock.
func (c *chrome) fullest() *spares {
	best, most := -1, -1
	for i, s := range c.spare {
		s.mu.Lock()
		owed := s.owed
		s.mu.Unlock()
		if owed > most {
			best, most = i, owed
		}
	}
	if best < 0 {
		return nil
	}
	s := c.spare[best]
	c.spare = slices.Delete(c.spare, best, best+1)
	return s
}

// pages is how to open pages for a picture: spares if there are any. Call done
// after, with whether another picture is to be expected.
func (c *chrome) pages(ctx context.Context) (next func(width, height int) (*rod.Page, error), done func(another bool), err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var s *spares
	c.mu.Lock()
	s = c.fullest()
	c.mu.Unlock()
	had := s != nil
	if !had {
		if s, err = c.newSpares(); err != nil {
			return nil, nil, err
		}
	}
	return func(width, height int) (*rod.Page, error) { return s.next(ctx, width, height) },
		func(another bool) {
			if !had && !another {
				s.close()
				return
			}
			if !s.clear() {
				s.close()
				if !another {
					return
				}
				if s, err = c.newSpares(); err != nil {
					return
				}
			}
			c.mu.Lock()
			room := len(c.spare) < maxScenes
			if room {
				c.spare = append(c.spare, s)
				if another && len(c.spare) == 1 {
					s.fill()
				}
			}
			c.mu.Unlock()
			if !room {
				s.close()
			}
		}, nil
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

// surroundings is Chrome's environment. Its crash reports go to a folder of
// its own: where it can't make one, as in a container run as a user without a
// home, it may not start.
func surroundings(w way, all []string, files string) []string {
	env := environment(all)
	if !w.apart {
		return append(slices.DeleteFunc(env, func(entry string) bool {
			return strings.HasPrefix(entry, "XDG_CONFIG_HOME=")
		}), "XDG_CONFIG_HOME="+files)
	}
	// Another user can't use the server's
	return append(slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return name == "HOME" || name == "TMPDIR" || name == "USER" || strings.HasPrefix(name, "XDG_")
	}), "HOME="+files, "TMPDIR="+files)
}

// start has Chrome running, and able to open a page.
func start(program string, w way) (*chrome, error) {
	files, err := os.MkdirTemp("", "photoframe-chrome-*")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(program, arguments(w, files)...)
	cmd.Env = surroundings(w, os.Environ(), files)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if w.apart {
		asStranger(cmd)
		cmd.Dir = files // It can't use the server's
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
			b.idle = time.AfterFunc(b.idleFor(time.Now()), b.closeIdle)
		}
	}, nil
}

func (b *browser) idleFor(now time.Time) time.Duration {
	return max(browserIdleTimeout, previewIdleTimeout-now.Sub(b.previewed))
}

// previewing keeps Chrome for the next preview.
func (b *browser) previewing() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.previewed = time.Now()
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
	page, err := blank(own)
	if err != nil {
		return nil, err
	}
	return page, resize(page, width, height)
}

func resize(page *rod.Page, width, height int) error {
	err := page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: width, Height: height, DeviceScaleFactor: 1})
	if err != nil {
		return fmt.Errorf("failed to create page: %w", err)
	}
	return nil
}

// blank is a new page of no certain size.
func blank(own *rod.Browser) (*rod.Page, error) {
	// In a window of its own: Chrome draws only the tab in front, and waits
	// forever for a picture of one behind it
	page, err := own.Page(proto.TargetCreateTarget{NewWindow: true})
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
