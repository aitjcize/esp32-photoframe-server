package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// GitHubWidgets gets widgets from public repos.
type GitHubWidgets struct {
	client *http.Client
	// Without the slash at the end; others in tests
	api, raw string
}

// The only hosts it asks, also after a redirect.
var gitHubHosts = []string{"api.github.com", "raw.githubusercontent.com"}

func NewGitHubWidgets() *GitHubWidgets {
	return GitHubWidgetsAt("https://"+gitHubHosts[0], "https://"+gitHubHosts[1])
}

// GitHubWidgetsAt asks other servers in its place, in tests.
func GitHubWidgetsAt(api, raw string) *GitHubWidgets {
	var hosts []string
	for _, one := range []string{api, raw} {
		if u, err := url.Parse(one); err == nil {
			hosts = append(hosts, u.Scheme+"://"+u.Host)
		}
	}
	return &GitHubWidgets{api: api, raw: raw, client: &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || !slices.Contains(hosts, req.URL.Scheme+"://"+req.URL.Host) {
				return errors.New("GitHub leads to another address")
			}
			return nil
		},
	}}
}

// GitHubPlace is a folder in a repo.
type GitHubPlace struct {
	Owner, Repo string
	Ref         string // A branch, tag or commit, empty for the usual branch
	Folder      string // Empty for the repo itself
}

var (
	ownerPattern  = regexp.MustCompile(`^[A-Za-z0-9](-?[A-Za-z0-9])*$`)
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

var errGitHubLink = errors.New("paste the address of a repo on github.com, or of a folder in one")

// ParseGitHubLink reads an address as the browser shows it: of a repo, a
// folder in it, or the widget.yaml there.
func ParseGitHubLink(link string) (GitHubPlace, error) {
	link = strings.TrimSpace(link)
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil ||
		!slices.Contains([]string{"github.com", "www.github.com"}, strings.ToLower(u.Host)) {
		return GitHubPlace{}, errGitHubLink
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return GitHubPlace{}, errGitHubLink
	}
	at := GitHubPlace{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git")}
	if !ownerPattern.MatchString(at.Owner) || !repoPattern.MatchString(at.Repo) || strings.Trim(at.Repo, ".") == "" {
		return GitHubPlace{}, errGitHubLink
	}
	if parts = parts[2:]; len(parts) == 0 {
		return at, nil
	}
	if len(parts) < 2 || parts[0] != "tree" && parts[0] != "blob" || slices.Contains(parts, "..") || slices.Contains(parts, "") {
		return GitHubPlace{}, errGitHubLink
	}
	at.Ref = parts[1]
	folder := parts[2:]
	if parts[0] == "blob" {
		if len(folder) == 0 || folder[len(folder)-1] != "widget.yaml" {
			return GitHubPlace{}, errors.New("that is a file; paste the address of the widget's folder")
		}
		folder = folder[:len(folder)-1]
	}
	at.Folder = strings.Join(folder, "/")
	return at, nil
}

func (g *GitHubWidgets) get(ctx context.Context, address string, most int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "esp32-photoframe-server")
	res, err := g.client.Do(req)
	if err != nil {
		return nil, 0, errors.New("GitHub can't be reached")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, most))
	if err != nil {
		return nil, 0, errors.New("GitHub stopped answering")
	}
	return body, res.StatusCode, nil
}

// Latest is the last commit that changed what is there.
func (g *GitHubWidgets) Latest(ctx context.Context, at GitHubPlace) (string, error) {
	ask := url.Values{"per_page": {"1"}}
	if at.Ref != "" {
		ask.Set("sha", at.Ref)
	}
	if at.Folder != "" {
		ask.Set("path", at.Folder)
	}
	body, status, err := g.get(ctx, fmt.Sprintf("%s/repos/%s/%s/commits?%s", g.api, at.Owner, at.Repo, ask.Encode()), 1<<20)
	if err != nil {
		return "", err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return "", errors.New("GitHub has no such public repo, or not that branch")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return "", errors.New("GitHub takes no more questions from here for now; try again in an hour")
	default:
		return "", fmt.Errorf("GitHub answered with error %d", status)
	}
	var commits []struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(body, &commits); err != nil {
		return "", errors.New("GitHub's answer makes no sense")
	}
	if len(commits) == 0 {
		return "", errors.New("there is no such folder in that repo")
	}
	if !commitPattern.MatchString(commits[0].SHA) {
		return "", errors.New("GitHub's answer makes no sense")
	}
	return commits[0].SHA, nil
}

// Get is the widget there as of a commit, the latest if empty. Only the files a
// widget has are asked for.
func (g *GitHubWidgets) Get(ctx context.Context, at GitHubPlace, commit string) (widget.Files, widget.Origin, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var none widget.Origin
	// Theirs would be called like ours or the owner's
	if owner := strings.ToLower(at.Owner); owner == widget.Local || owner == "core" {
		return nil, none, fmt.Errorf("widgets of the GitHub user %s can't be installed: that name has another meaning here", at.Owner)
	}
	if commit == "" {
		latest, err := g.Latest(ctx, at)
		if err != nil {
			return nil, none, err
		}
		commit = latest
	} else if !commitPattern.MatchString(commit) {
		return nil, none, errors.New("that is not a commit")
	}
	files := widget.Files{}
	for _, name := range widget.FileNames() {
		where := (&url.URL{Path: path.Join("/", at.Owner, at.Repo, commit, at.Folder, name)}).EscapedPath()
		// One more byte than it may have, for that to be told
		raw, status, err := g.get(ctx, g.raw+where, widget.MaxFile+1)
		if err != nil {
			return nil, none, err
		}
		switch status {
		case http.StatusOK:
			files[name] = raw
		case http.StatusNotFound:
			if name == "widget.yaml" {
				return nil, none, errors.New("there is no widget.yaml; paste the address of the widget's own folder")
			}
		default:
			return nil, none, fmt.Errorf("GitHub answered with error %d", status)
		}
	}
	// It can't pass for somebody else's
	if w, _ := widget.Load(files); w != nil && w.ID != "" {
		author, _, _ := strings.Cut(w.ID, "/")
		if owner := strings.ToLower(at.Owner); author != owner {
			return nil, none, fmt.Errorf("widget.yaml: its id is %s, but here it has to begin with %s/", w.ID, owner)
		}
	}
	return files, widget.Origin{
		From: widget.FromGitHub, Repo: at.Owner + "/" + at.Repo, Ref: at.Ref, Folder: at.Folder, Commit: commit,
		At: time.Now().UTC().Truncate(time.Second),
	}, nil
}

// PlaceOf is where a widget from GitHub came from.
func PlaceOf(o widget.Origin) GitHubPlace {
	owner, repo, _ := strings.Cut(o.Repo, "/")
	return GitHubPlace{Owner: owner, Repo: repo, Ref: o.Ref, Folder: o.Folder}
}
