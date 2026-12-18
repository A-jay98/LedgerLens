// Package httpapi implements the OpenAPI contract in api/openapi.yaml.
package httpapi

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../api/openapi.yaml

import (
	"context"
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/a-jay98/ledgerlens/internal/buildinfo"
)

type server struct{}

// GetHealth implements StrictServerInterface.
func (server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	bi := buildinfo.Get()
	return GetHealth200JSONResponse{Status: HealthStatusOk, Version: bi.Version, Commit: bi.Commit}, nil
}

// NewRouter serves the API under /api and the single-page app (spa) for every
// other path. spa may be nil (API only).
func NewRouter(spa fs.FS) http.Handler {
	r := chi.NewRouter()
	api := NewStrictHandler(server{}, nil)
	r.Route("/api", func(r chi.Router) {
		HandlerFromMux(api, r)
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "not found", http.StatusNotFound)
		})
	})
	if spa != nil {
		r.NotFound(spaHandler(spa).ServeHTTP)
	}
	return r
}

// spaHandler serves files from spa, falling back to index.html for client-side routes.
func spaHandler(spa fs.FS) http.Handler {
	files := http.FileServerFS(spa)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		name := strings.TrimPrefix(req.URL.Path, "/")
		if name != "" {
			if f, err := spa.Open(name); err == nil {
				st, serr := f.Stat()
				_ = f.Close()
				if serr == nil && !st.IsDir() {
					if strings.HasPrefix(name, "assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					}
					files.ServeHTTP(w, req)
					return
				}
			}
			if strings.HasPrefix(name, "assets/") {
				http.NotFound(w, req) // a stale hashed asset must not turn into index.html
				return
			}
		}
		index, err := spa.Open("index.html")
		if err != nil {
			http.Error(w, "web app not built (run `make web-embed`)", http.StatusServiceUnavailable)
			return
		}
		_ = index.Close()
		req2 := req.Clone(req.Context())
		req2.URL.Path = "/"
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, req2)
	})
}
