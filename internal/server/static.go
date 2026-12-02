package server

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/maybeenang/covercraft/web"
)

const placeholderSPAHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>CoverCraft Studio</title>
</head>
<body>
  <main>
    <h1>CoverCraft API Server</h1>
    <p>Static Studio UI assets are not bundled yet. API endpoints remain active under <code>/api/*</code>.</p>
  </main>
</body>
</html>
`

func newStaticHandler() http.Handler {
	subFS, subErr := fs.Sub(web.DistFS, "dist")
	if subErr != nil {
		return newStaticHandlerFromFS(nil)
	}
	return newStaticHandlerFromFS(subFS)
}

func newStaticHandlerFromFS(subFS fs.FS) http.Handler {
	var indexBytes []byte
	hasIndex := false
	if subFS != nil {
		if raw, err := fs.ReadFile(subFS, "index.html"); err == nil {
			indexBytes = raw
			hasIndex = true
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSONError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}

		cleaned := path.Clean("/" + r.URL.Path)
		relPath := strings.TrimPrefix(cleaned, "/")

		if subFS != nil && relPath != "" && relPath != "index.html" && !isHiddenPath(relPath) {
			if f, err := subFS.Open(relPath); err == nil {
				defer f.Close()
				if info, statErr := f.Stat(); statErr == nil && !info.IsDir() {
					if rs, ok := f.(io.ReadSeeker); ok {
						if ctype := mime.TypeByExtension(path.Ext(relPath)); ctype != "" {
							w.Header().Set("Content-Type", ctype)
						}
						w.Header().Set("X-Content-Type-Options", "nosniff")
						http.ServeContent(w, r, info.Name(), info.ModTime(), rs)
						return
					}
				}
			}
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		if hasIndex {
			_, _ = w.Write(indexBytes)
			return
		}
		_, _ = io.WriteString(w, placeholderSPAHTML)
	})
}

func isHiddenPath(relPath string) bool {
	for _, seg := range strings.Split(relPath, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}
