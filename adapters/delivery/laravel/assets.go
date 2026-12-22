package laravel

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

// The built page. Without a build the folder holds only its placeholder, so that Go compiles and
// its tests run with no Node.
//
//go:embed all:dist
var built embed.FS

// assets is the built page. The manifest is read at every render, so that a folder given in place
// of the embedded one may be built again while the daemon runs.
type assets struct{ files fs.FS }

type chunk struct {
	File    string   `json:"file"`
	CSS     []string `json:"css"`
	Imports []string `json:"imports"`
}

func newAssets(files fs.FS) (assets, error) {
	if files == nil {
		var err error
		if files, err = fs.Sub(built, "dist"); err != nil {
			return assets{}, err
		}
	}
	a := assets{files}
	_, _, err := a.manifest()
	return a, err
}

func (a assets) manifest() (map[string]chunk, []byte, error) {
	raw, err := fs.ReadFile(a.files, "manifest.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, errors.New("the page is not built: run `make build`")
	}
	if err != nil {
		return nil, nil, err
	}
	var chunks map[string]chunk
	if err := json.Unmarshal(raw, &chunks); err != nil {
		return nil, nil, fmt.Errorf("the page's manifest cannot be read, run `make build`: %w", err)
	}
	return chunks, raw, nil
}

// version names the build, so that a page of another one reloads in full.
func (a assets) version() string {
	_, raw, err := a.manifest()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// tags are what the root view needs to load an entry: its styles and its script.
func (a assets) tags(entry string) (template.HTML, error) {
	chunks, _, err := a.manifest()
	if err != nil {
		return "", err
	}
	main, ok := chunks[entry]
	if !ok {
		return "", fmt.Errorf("the built page has no entry %q", entry)
	}
	var b strings.Builder
	seen := map[string]bool{}
	var styles func(c chunk)
	styles = func(c chunk) {
		for _, file := range c.CSS {
			if !seen[file] {
				seen[file] = true
				fmt.Fprintf(&b, `<link rel="stylesheet" href="/build/%s">`, template.HTMLEscapeString(file))
			}
		}
		for _, name := range c.Imports {
			if !seen[name] {
				seen[name] = true
				styles(chunks[name])
			}
		}
	}
	styles(main)
	fmt.Fprintf(&b, `<script type="module" src="/build/%s"></script>`, template.HTMLEscapeString(main.File))
	return template.HTML(b.String()), nil
}

// handler serves what is under assets/: those names carry a hash of their content, so a browser
// may keep them for good.
func (a assets) handler() http.Handler {
	files := http.StripPrefix("/build/", http.FileServerFS(a.files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/build/")
		info, err := fs.Stat(a.files, name)
		if !strings.HasPrefix(name, "assets/") || err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}
