// Package look holds what the lab's own pages share: the typefaces, the colours
// and the mark. The web shop in till/shop is another company, so it doesn't use it.
package look

import (
	"embed"
	"net/http"
)

//go:embed files
var files embed.FS

// Add serves the shared files at /look/.
func Add(mux *http.ServeMux) {
	mux.HandleFunc("GET /look/{file}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, files, "files/"+r.PathValue("file"))
	})
}
