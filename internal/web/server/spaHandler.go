package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"k8s.io/klog/v2"
)

type spaHandler struct {
	staticPath string
	indexPath  string
}

func newSpaHandler(staticPath string) spaHandler {
	return spaHandler{
		staticPath: staticPath,
		indexPath:  "index.html",
	}
}

// ServeHTTP inspects the URL path to locate a file within the static dir
// on the SPA handler. If a file is found, it will be served. If not, the
// file located at the index path on the SPA handler will be served.
func (h spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	basePath, err := filepath.Abs(h.staticPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	root, err := os.OpenRoot(basePath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer root.Close()

	cleanURLPath := path.Clean("/" + r.URL.Path)
	relPath := filepath.FromSlash(strings.TrimPrefix(cleanURLPath, "/"))
	if relPath == "" {
		relPath = "."
	}

	klog.V(2).InfoS("Serving static file",
		"localPath", filepath.Join(basePath, relPath),
		"urlPath", r.URL.Path)

	file, err := root.Open(relPath)
	if os.IsNotExist(err) {
		// No dice, serve index.html instead, with 1d caching.
		w.Header().Add("cache-control", "max-age=86400")
		serveRootFile(w, r, root, h.indexPath)
		return
	}
	if err != nil {
		// An error we haven't accounted for, respond with HTTP 500.
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer file.Close()

	fi, err := file.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if fi.IsDir() {
		w.Header().Add("cache-control", "max-age=86400")
		serveRootFile(w, r, root, h.indexPath)
		return
	}

	// All good, let's serve the static file.
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		// Assets have hashes in their names, so a new version produces a new asset.
		w.Header().Add("cache-control", "max-age=31556736, immutable")
	} else {
		// Non-assets like the index.html could change per release, but still
		// deserve some caching.
		w.Header().Add("cache-control", "max-age=86400")
	}
	http.ServeContent(w, r, relPath, fi.ModTime(), file)
}

func serveRootFile(w http.ResponseWriter, r *http.Request, root *os.Root, name string) {
	file, err := root.Open(name)
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	defer file.Close()

	fi, err := file.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, name, fi.ModTime(), file)
}
