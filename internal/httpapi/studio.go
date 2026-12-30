package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/franpossetto/img-delivery-service/studio"
)

func (s *Server) registerStudioRoutes(mux *http.ServeMux) {
	distFS, err := fs.Sub(studio.StudioFS, "dist")
	if err != nil {
		s.logger.Warn("studio assets not embedded; rebuild with -tags studio or deploy studio separately", "error", err)
		return
	}

	indexBytes, err := fs.ReadFile(distFS, "index.html")
	if err != nil {
		s.logger.Warn("studio assets not embedded; rebuild with -tags studio or deploy studio separately", "error", err)
		return
	}

	fileServer := http.FileServer(http.FS(distFS))

	serveIndex := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	}

	mux.HandleFunc("GET /studio", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/studio/", http.StatusPermanentRedirect)
	})

	mux.HandleFunc("GET /studio/", func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/studio/")
		rel = path.Clean("/" + rel)
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" || rel == "index.html" {
			serveIndex(w)
			return
		}

		if info, err := fs.Stat(distFS, rel); err == nil && !info.IsDir() {
			if strings.HasPrefix(rel, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.StripPrefix("/studio/", fileServer).ServeHTTP(w, r)
			return
		}

		// SPA fallback to index.html for client-side routes.
		serveIndex(w)
	})
}
