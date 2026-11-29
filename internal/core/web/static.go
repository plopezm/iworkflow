package web

import (
	"net/http"
	"os"
	"path"
	"strings"
)

// manifestSuffix is the extension of a web app manifest, which the system MIME tables often do not know.
const manifestSuffix string = ".webmanifest"

// manifestMediaType is the media type browsers expect for a web app manifest.
const manifestMediaType string = "application/manifest+json"

// StaticHandler serves the built assets (CSS, JS, fonts, the web app manifest) from dir under /static/.
func StaticHandler(dir string) http.Handler {
	files := http.StripPrefix("/static/", http.FileServer(http.FS(os.DirFS(dir))))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// File extensions are matched case-insensitively: "manifest.WebManifest" is still a manifest.
		if strings.EqualFold(path.Ext(r.URL.Path), manifestSuffix) {
			w.Header().Set("Content-Type", manifestMediaType)
		}
		// The assets are not fingerprinted: without this a phone keeps a stale app.css after an update and shows the
		// new markup unstyled. no-cache still lets the browser reuse the file through a cheap conditional request.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
