package api

// CORS as Python's CORSMiddleware (Starlette) is set up in backend/main.py: the listed origins, credentials allowed,
// every method and header.

import (
	"net/http"
	"slices"
	"strings"
)

// allMethods is what allow_methods=["*"] means for Starlette.
var allMethods = []string{"DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"}

// cors answers preflights (OPTIONS with Access-Control-Request-Method from a browser) itself and adds the headers to
// the answers for an allowed origin. A request without Origin passes as it is.
func cors(next http.Handler, origins []string) http.Handler {
	allowAll := slices.Contains(origins, "*")
	allowed := func(origin string) bool { return allowAll || slices.Contains(origins, origin) }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			// Credentials are on, so the origin is always named, never "*"
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", strings.Join(allMethods, ", "))
			h.Set("Access-Control-Max-Age", "600")
			h.Set("Access-Control-Allow-Credentials", "true")
			var failures []string
			if allowed(origin) {
				h.Set("Access-Control-Allow-Origin", origin)
			} else {
				failures = append(failures, "origin")
			}
			if !slices.Contains(allMethods, r.Header.Get("Access-Control-Request-Method")) {
				failures = append(failures, "method")
			}
			if requested := r.Header.Get("Access-Control-Request-Headers"); requested != "" {
				h.Set("Access-Control-Allow-Headers", requested)
			}
			h.Set("Content-Type", "text/plain; charset=utf-8")
			if failures != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte("Disallowed CORS " + strings.Join(failures, ", ")))
				return
			}
			_, _ = w.Write([]byte("OK"))
			return
		}
		h.Set("Access-Control-Allow-Credentials", "true")
		switch {
		case allowAll && r.Header.Get("Cookie") == "":
			h.Set("Access-Control-Allow-Origin", "*")
		case allowAll:
			// A request with cookies needs the origin named
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
		case allowed(origin):
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
		}
		next.ServeHTTP(w, r)
	})
}
