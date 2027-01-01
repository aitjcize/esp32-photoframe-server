// Package widgetcmd is the command for people, agents and CI who make widgets:
//
//	photoframe-server widget check [--json] <folder>
//	photoframe-server widget preview [--out <folder>] <folder>
package widgetcmd

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

const usage = `Usage:
  widget check [--json] <folder>            find mistakes in a widget
  widget preview [--out <folder>] <folder>  draw it as it looks on e-paper
`

// Run runs the command and returns its exit code: 1 for a widget with
// mistakes, 2 for a wrong call.
func Run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprint(errOut, usage) }
	asJSON, to := false, ""
	switch args[0] {
	case "check":
		flags.BoolVar(&asJSON, "json", false, "")
	case "preview":
		flags.StringVar(&to, "out", "", "")
	default:
		flags.Usage()
		return 2
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 1 {
		if err == nil {
			flags.Usage()
		}
		return 2
	}
	folder := flags.Arg(0)

	// The server's log is of no use here
	before := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(before)

	w, err := widget.Load(os.DirFS(folder))
	if args[0] == "check" {
		return report(w, check(w, err), asJSON, out)
	}
	if err != nil {
		return report(w, check(w, err), false, out)
	}
	if to == "" {
		to = filepath.Join(folder, "preview")
	}
	if err := preview(w, to, out, errOut); err != nil {
		fmt.Fprintf(errOut, "error: %v\n", err)
		return 1
	}
	return 0
}

// atOnce is how many pictures are drawn at a time.
const atOnce = 4

// Problem is something wrong with a widget.
type Problem = service.WidgetProblem

func report(w *widget.Widget, problems []Problem, asJSON bool, out io.Writer) int {
	code := 0
	if len(problems) > 0 {
		code = 1
	}
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(map[string]any{"id": w.ID, "ok": code == 0, "problems": problems})
		return code
	}
	for _, p := range problems {
		fmt.Fprintf(out, "%s: %s\n", p.Where, p.Message)
	}
	if code == 0 {
		fmt.Fprintf(out, "%s %s is fine\n", w.ID, w.Version)
	}
	return code
}

// painter draws a widget of whoever runs this. Next to a server's data it keeps
// to the server's rules.
func painter() *widget.Painter {
	private := serversFiles(os.Getenv, os.Stat)
	p := widget.NewPainter(private...)
	p.Unguarded = len(private) == 0
	return p
}

// serversFiles are the data of a server that is here, in the places main has.
func serversFiles(env func(string) string, stat func(string) (os.FileInfo, error)) []string {
	var found []string
	for _, one := range [][2]string{{"DB_PATH", "esp32-photoframe/photoframe.db"}, {"DATA_DIR", "esp32-photoframe/data"}} {
		name := env(one[0])
		if name == "" {
			name = one[1]
		}
		if _, err := stat(name); !os.IsNotExist(err) {
			found = append(found, name)
		}
	}
	return found
}

// check tells what is wrong with a widget. loading is what was wrong with its
// files.
func check(w *widget.Widget, loading error) []Problem {
	if loading != nil {
		return service.FileProblems(loading)
	}
	p := painter()
	defer p.Close()
	problems, err := service.CheckWidget(context.Background(), p, w, atOnce, nil, nil)
	if err != nil {
		return []Problem{{Where: "drawing", Message: err.Error()}}
	}
	return problems
}

// preview writes a widget in every view as the panel shows it, in the panel's
// own colors.
func preview(w *widget.Widget, to string, out, errOut io.Writer) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	p := painter()
	defer p.Close()
	drawn := make([]bool, len(service.WidgetViews(w, service.WidgetPanels)))
	problems, err := service.CheckWidget(context.Background(), p, w, atOnce,
		func(service.WidgetView) bool { return true },
		func(i int, v service.WidgetView, png []byte) error {
			drawn[i] = true
			return os.WriteFile(filepath.Join(to, v.FileName()), png, 0o644)
		})
	if err != nil {
		return err
	}
	missing := false
	for i, v := range service.WidgetViews(w, service.WidgetPanels) {
		if drawn[i] {
			fmt.Fprintln(out, filepath.Join(to, v.FileName()))
		}
		missing = missing || !drawn[i]
	}
	said := make([]string, len(problems))
	for i, p := range problems {
		said[i] = p.Where + ": " + p.Message
	}
	if missing {
		return fmt.Errorf("not all could be drawn\n%s", strings.Join(said, "\n"))
	}
	for _, one := range said {
		fmt.Fprintln(errOut, one)
	}
	return nil
}
