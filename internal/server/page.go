package server

import (
	"net/http"

	"github.com/itumor/ideamill/web"
)

func init() {
	register(func(s *Server) {
		files := http.FileServerFS(web.Files)
		s.handle("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				writeError(w, http.StatusMethodNotAllowed, "Use GET for the files of the page.")
				return
			}
			// The files change with the program, so the browser asks each time.
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, r)
		})
		s.handle("/api/", func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "Use a documented method and path: "+r.Method+" "+r.URL.Path+" does not exist.")
		})
	})
}
