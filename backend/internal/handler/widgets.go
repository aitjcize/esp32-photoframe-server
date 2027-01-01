package handler

import (
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// WidgetsHandler has the widgets people add to this server.
type WidgetsHandler struct {
	db      *gorm.DB
	library *widget.Library
	gitHub  *service.GitHubWidgets
	pages   *service.PagePainter
}

func NewWidgetsHandler(db *gorm.DB, library *widget.Library, gitHub *service.GitHubWidgets, pages *service.PagePainter) *WidgetsHandler {
	return &WidgetsHandler{db: db, library: library, gitHub: gitHub, pages: pages}
}

// addedWidget is one of them as it is listed.
type addedWidget struct {
	*widget.Widget
	Origin widget.Origin `json:"origin"`
	// What it gets to see, in words
	Reads []string `json:"reads"`
	// The names of the pages it is on
	Pages []string `json:"pages"`
}

func added(one *widget.Installed, pages []string) *addedWidget {
	if pages == nil {
		pages = []string{}
	}
	return &addedWidget{Widget: one.Widget, Origin: one.Origin, Reads: one.Reads(), Pages: pages}
}

// respondWidgetError answers for a widget that couldn't be used. Others are
// mistakes in it, or in what was asked for.
func respondWidgetError(c echo.Context, err error) error {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, widget.ErrNoWidget):
		status = http.StatusNotFound
	case errors.Is(err, widget.ErrInstalled):
		status = http.StatusConflict
	}
	what := err.Error()
	if !strings.HasPrefix(what, "widget.") && !strings.HasPrefix(what, "sample.") {
		what = strings.ToUpper(what[:1]) + what[1:]
	}
	return respondError(c, status, what)
}

// byAgent tells whether a key to make widgets with is used. It is for the
// owner's own ones only.
func byAgent(c echo.Context) bool { return c.Get("scope") == model.ScopeWidgets }

func isLocal(id string) bool { return strings.HasPrefix(id, widget.Local+"/") }

// List lists the widgets that were added, and the folders of some that can't
// be used. An agent gets those called local/.
// GET /api/widgets/installed -> {widgets, broken: [{id, error}]}
func (h *WidgetsHandler) List(c echo.Context) error {
	on, err := service.PagesWith(h.db)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	h.library.Reload() // One may be worked on in its folder
	widgets := []*addedWidget{}
	for _, one := range h.library.All() {
		if byAgent(c) && !isLocal(one.ID) {
			continue
		}
		widgets = append(widgets, added(one, on[one.ID]))
	}
	type bad struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	broken := []bad{}
	for id, why := range h.library.Broken() {
		if byAgent(c) && !isLocal(id) {
			continue
		}
		broken = append(broken, bad{id, why})
	}
	slices.SortFunc(broken, func(a, b bad) int { return strings.Compare(a.ID, b.ID) })
	return c.JSON(http.StatusOK, map[string]any{"widgets": widgets, "broken": broken})
}

// given is a widget that was sent, or named by its address on GitHub.
type given struct {
	URL string `json:"url"`
	// The one that was looked at, the latest without
	Commit  string `json:"commit"`
	Replace bool   `json:"replace" form:"replace"`
	Draw    bool   `json:"draw" form:"draw"`

	files  widget.Files
	origin widget.Origin
}

func (h *WidgetsHandler) given(c echo.Context) (*given, error) {
	var g given
	if err := c.Bind(&g); err != nil {
		return nil, errors.New("invalid request")
	}
	if g.URL != "" && byAgent(c) {
		return nil, errors.New("this token can only send a zip")
	}
	if g.URL != "" {
		at, err := service.ParseGitHubLink(g.URL)
		if err != nil {
			return nil, err
		}
		g.files, g.origin, err = h.gitHub.Get(c.Request().Context(), at, g.Commit)
		return &g, err
	}
	header, err := c.FormFile("file")
	if err != nil {
		return nil, errors.New("send a zip, or the address of a widget on GitHub")
	}
	f, err := header.Open()
	if err != nil {
		return nil, errors.New("the file can't be read")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, widget.MaxZip+1))
	if err != nil {
		return nil, errors.New("the file can't be read")
	}
	g.files, err = widget.FilesInZip(raw)
	g.origin = widget.Origin{From: widget.FromZip, At: time.Now().UTC().Truncate(time.Second)}
	return &g, err
}

// Look tells what a widget is before it is installed. Its code runs only for
// pictures of it.
// POST /api/widgets/look  a zip as file, or {url, commit}; draw for pictures
// -> {widget, reads, origin, installed, pictures: [{size, image, problems}]}
// with the one it would replace as installed, or broken if that can't be used
func (h *WidgetsHandler) Look(c echo.Context) error {
	g, err := h.given(c)
	if err != nil {
		return respondWidgetError(c, err)
	}
	w, err := widget.Check(g.files)
	if err != nil {
		return respondWidgetError(c, err)
	}
	answer := map[string]any{"widget": w, "reads": w.Reads(), "origin": g.origin}
	if there := h.library.Find(w.ID); there != nil {
		answer["installed"] = added(there, nil)
	} else if h.library.Has(w.ID) {
		answer["broken"] = true
	}
	if g.Draw {
		if answer["pictures"], err = h.pages.WidgetPictures(c.Request().Context(), w); err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
	}
	return c.JSON(http.StatusOK, answer)
}

// Try checks a widget for its author and shows it as panels do, without adding
// it. Mistakes in it are an answer too.
// POST /api/widgets/try  a zip as file; pictures: some, or all kinds of panels
// -> {problems: [{where, message}], pictures: [{name, image}]}
func (h *WidgetsHandler) Try(c echo.Context) error {
	wanted := map[string]func(service.WidgetView) bool{
		"": nil,
		"some": func(v service.WidgetView) bool {
			return v.Panel.Name == "six-colors-7in" || v.Panel.Name == "four-colors-4in" && v.Hung == "landscape"
		},
		"all": func(service.WidgetView) bool { return true },
	}
	g, err := h.given(c)
	if err != nil {
		return respondWidgetError(c, err)
	}
	pick, known := wanted[c.FormValue("pictures")]
	if !known {
		return respondError(c, http.StatusBadRequest, "pictures is some or all")
	}
	w, err := widget.Check(g.files)
	if err != nil {
		return c.JSON(http.StatusOK, service.TriedWidget{Problems: service.FileProblems(err), Pictures: []service.WidgetShot{}})
	}
	tried, err := h.pages.TryWidget(c.Request().Context(), w, pick)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, tried)
}

// Install adds a widget. One of the same name is only replaced with replace. An
// agent sends a zip with one called local/.
// POST /api/widgets/install  as for Look
func (h *WidgetsHandler) Install(c echo.Context) error {
	g, err := h.given(c)
	if err != nil {
		return respondWidgetError(c, err)
	}
	w, err := widget.Check(g.files)
	if err != nil {
		return respondWidgetError(c, err)
	}
	if byAgent(c) {
		if !isLocal(w.ID) {
			return respondError(c, http.StatusForbidden, "This token can only add widgets whose id begins with local/")
		}
		g.origin.From = widget.FromAgent
	}
	one, err := h.library.Install(g.files, g.origin, g.Replace)
	return h.installed(c, one, err)
}

func (h *WidgetsHandler) installed(c echo.Context, one *widget.Installed, err error) error {
	if errors.Is(err, widget.ErrInstalled) || errors.Is(err, widget.ErrTooMany) {
		return respondWidgetError(c, err)
	}
	if err != nil {
		log.Printf("widget not stored: %v", err)
		return respondError(c, http.StatusInternalServerError, "The widget could not be stored on the server")
	}
	log.Printf("widget %s %s installed (%s)", one.ID, one.Version, one.Origin.From)
	return c.JSON(http.StatusOK, added(one, nil))
}

func widgetID(c echo.Context) string { return c.Param("author") + "/" + c.Param("name") }

// Copy makes one of ours or an added one a local widget, to change it.
// POST /api/widgets/:author/:name/copy  {id: "my-clock", name: "My clock"}
func (h *WidgetsHandler) Copy(c echo.Context) error {
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	files, origin, err := h.library.Copied(widgetID(c), req.ID, req.Name)
	if err != nil {
		return respondWidgetError(c, err)
	}
	one, err := h.library.Install(files, origin, false)
	return h.installed(c, one, err)
}

// Zip is a widget as a file, to share it or to work on it. An agent gets the
// owner's and ours, to learn from.
// GET /api/widgets/:author/:name/zip
func (h *WidgetsHandler) Zip(c echo.Context) error {
	if byAgent(c) && !isLocal(widgetID(c)) && c.Param("author") != "core" {
		return respondError(c, http.StatusForbidden, "This token is only for widgets called local/ and core/")
	}
	files, err := h.library.FilesOf(widgetID(c))
	if err != nil {
		return respondWidgetError(c, err)
	}
	// Found above, so it has no other characters than an ID can have
	name := c.Param("name")
	raw, err := files.Zip(name)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	c.Response().Header().Set(echo.HeaderContentDisposition, `attachment; filename="`+name+`.zip"`)
	return c.Blob(http.StatusOK, "application/zip", raw)
}

// Pictures are those of a widget here with its sample data.
// GET /api/widgets/:author/:name/pictures
func (h *WidgetsHandler) Pictures(c echo.Context) error {
	w := widget.Find(widgetID(c))
	if w == nil {
		return respondWidgetError(c, widget.ErrNoWidget)
	}
	pictures, err := h.pages.WidgetPictures(c.Request().Context(), w)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, pictures)
}

// Update tells whether GitHub has a newer one. It is never installed by itself.
// GET /api/widgets/:author/:name/update -> {commit, newer}
func (h *WidgetsHandler) Update(c echo.Context) error {
	one := h.library.Find(widgetID(c))
	if one == nil {
		return respondWidgetError(c, widget.ErrNoWidget)
	}
	if one.Origin.From != widget.FromGitHub {
		return respondWidgetError(c, errors.New("this widget is not from GitHub"))
	}
	commit, err := h.gitHub.Latest(c.Request().Context(), service.PlaceOf(one.Origin))
	if err != nil {
		return respondWidgetError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"commit": commit, "newer": commit != one.Origin.Commit})
}

// Remove takes a widget off the server, unless it is on a page.
// DELETE /api/widgets/:author/:name
func (h *WidgetsHandler) Remove(c echo.Context) error {
	id := widgetID(c)
	if !h.library.Has(id) {
		return respondWidgetError(c, widget.ErrNoWidget)
	}
	on, err := service.PagesWith(h.db)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	if pages := on[id]; len(pages) > 0 {
		return respondError(c, http.StatusConflict, "It is on "+strings.Join(pages, ", ")+". Take it off there first")
	}
	if err := h.library.Remove(id); err != nil {
		if errors.Is(err, widget.ErrNoWidget) {
			return respondWidgetError(c, err)
		}
		log.Printf("widget %s not removed: %v", id, err)
		return respondError(c, http.StatusInternalServerError, "The widget could not be removed from the server")
	}
	log.Printf("widget %s removed", id)
	return c.JSON(http.StatusOK, map[string]string{"status": "removed"})
}
