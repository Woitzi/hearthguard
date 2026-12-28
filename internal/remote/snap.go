package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Snaps (Ubuntu). snapd answers everybody on its socket; the command "snap" itself shows
// neither categories nor pictures. Ubuntu always has Python, but not curl.

// Snap as snapd describes it.
type Snap struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
	Version     string `json:"version"`
	License     string `json:"license"`
	Type        string `json:"type"` // app, base, snapd, …
	Confinement string `json:"confinement"`
	Icon        string `json:"icon"`
	Publisher   struct {
		Name       string `json:"display-name"`
		Validation string `json:"validation"`
	} `json:"publisher"`
	Categories []struct {
		Name string `json:"name"`
	} `json:"categories"`
	Media []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"media"`
	Apps []struct {
		Name string `json:"name"`
	} `json:"apps"` // only of installed ones
}

// SnapName as snapd allows it
var SnapName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// snapScript asks the paths in its arguments at the same time and prints one line of JSON.
// "categories" stands for all categories. No single quotes: it is passed in those.
const snapScript = `import http.client, json, socket, sys
from concurrent.futures import ThreadPoolExecutor
class Conn(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.settimeout(30)
        self.sock.connect("/run/snapd.socket")
def get(path):
    c = Conn("localhost")
    c.request("GET", path)
    r = json.loads(c.getresponse().read())
    if r.get("status-code") == 404:
        return []
    if r.get("type") == "error":
        raise SystemExit("snapd: " + r["result"]["message"])
    return r["result"]
paths = sys.argv[1:]
if paths == ["categories"]:
    paths = ["/v2/find?category=" + c["name"] for c in get("/v2/categories")]
found = {}
with ThreadPoolExecutor(4) as pool:
    for snaps in pool.map(get, paths):
        for s in snaps:
            found[s["name"]] = s
keep = ("name", "title", "summary", "description", "version", "license", "type", "confinement", "icon", "publisher", "categories", "media", "apps")
print(json.dumps([{k: s[k] for k in keep if k in s} for s in found.values()]))`

const hasSnap = `[ -S /run/snapd.socket ] && command -v python3 >/dev/null`

func snapCommand(path string) string { return "python3 -c '" + snapScript + "' " + Quote(path) }

func parseSnaps(out string) ([]Snap, error) {
	if out = strings.TrimSpace(out); out == "" { // no snapd
		return nil, nil
	}
	var all, apps []Snap
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return nil, errors.New(i18n.T("the PC answered incompletely"))
	}
	for _, s := range all {
		if s.Type == "app" && SnapName.MatchString(s.Name) {
			apps = append(apps, s)
		}
	}
	return apps, nil
}

// Snaps lists the snaps of all categories (up to 100 each).
func (p PC) Snaps(ctx context.Context) ([]Snap, error) { return p.snaps(ctx, "categories") }

// SearchSnaps searches the whole Snap Store.
func (p PC) SearchSnaps(ctx context.Context, term string) ([]Snap, error) {
	if strings.ContainsAny(term, `+=&|><!(){}[]^"~*?:\/`) {
		return nil, nil // snapd refuses these, no snap is called that
	}
	return p.snaps(ctx, "/v2/find?q="+url.QueryEscape(term))
}

func (p PC) snaps(ctx context.Context, path string) ([]Snap, error) {
	out, err := p.run(ctx, "if "+hasSnap+"; then "+snapCommand(path)+"; fi")
	if err != nil {
		return nil, err
	}
	return parseSnaps(out)
}
