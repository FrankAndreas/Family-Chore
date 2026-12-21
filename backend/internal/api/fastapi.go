package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// fastAPIErrors answers what no route handles as FastAPI did: an unknown path is 404 {"detail": "Not Found"}, a known
// path with another method 405 {"detail": "Method Not Allowed"} (with the Allow header), and a path that would match
// with a slash added or taken off is redirected there (307, Starlette's redirect_slashes).
func fastAPIErrors(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, pattern := mux.Handler(r)
		// The mux answers a missing slash with a 301 of its own, and names the route it would have taken
		slashMissing := strings.HasSuffix(pattern, "/{$}") && !strings.HasSuffix(r.URL.Path, "/")
		if pattern != "" && !slashMissing {
			mux.ServeHTTP(w, r) // not handler: the mux fills in the request's path values
			return
		}
		// A path that would match with a slash added or taken off is sent there (the mux has its own, relative, 301)
		if target := toggledSlash(mux, r); target != "" {
			http.Redirect(w, r, target, http.StatusTemporaryRedirect)
			return
		}
		// What the mux answers when it has no route: 404, 405 with Allow, or a redirect of an unclean path
		probe := &probeWriter{header: http.Header{}}
		handler.ServeHTTP(probe, r)
		switch probe.status {
		case http.StatusNotFound:
			writeDetail(w, http.StatusNotFound, "Not Found", nil)
		case http.StatusMethodNotAllowed:
			writeDetail(w, http.StatusMethodNotAllowed, "Method Not Allowed", probe.header)
		default:
			for name, values := range probe.header {
				w.Header()[name] = values
			}
			w.WriteHeader(probe.status)
			_, _ = w.Write(probe.body)
		}
	})
}

// toggledSlash is the address of the same request with a slash added or taken off the path, when a route matches
// that (Starlette: absolute, with the request's own scheme and host); "" when none does.
func toggledSlash(mux *http.ServeMux, r *http.Request) string {
	path := r.URL.Path
	if path == "" || path == "/" {
		return ""
	}
	other := strings.TrimSuffix(path, "/")
	if other == path {
		other = path + "/"
	}
	probe := r.Clone(r.Context())
	probe.URL.Path = other
	probe.URL.RawPath = ""
	if _, pattern := mux.Handler(probe); pattern == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	target := scheme + "://" + r.Host + other
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	return target
}

func writeDetail(w http.ResponseWriter, status int, detail string, header http.Header) {
	for name, values := range header {
		if name == "Allow" {
			w.Header()[name] = values
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
}

// probeWriter keeps what the mux's own error handlers write.
type probeWriter struct {
	header http.Header
	status int
	body   []byte
}

func (p *probeWriter) Header() http.Header { return p.header }
func (p *probeWriter) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}
func (p *probeWriter) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	p.body = append(p.body, b...)
	return len(b), nil
}
