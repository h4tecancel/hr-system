package httpserver

import (
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Get registers a read handler for GET and HEAD.
func Get(router chi.Router, pattern string, handler http.HandlerFunc) {
	router.Get(pattern, handler)
	router.Head(pattern, handler)
}

// CanonicalPath redirects unclean URLs and decodes escaped path segments for Chi.
func CanonicalPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect || r.URL.Path == "*" {
			next.ServeHTTP(w, r)
			return
		}

		escaped := r.URL.EscapedPath()
		clean := path.Clean("/" + strings.TrimPrefix(escaped, "/"))
		if clean != "/" && strings.HasSuffix(escaped, "/") {
			clean += "/"
		}
		if clean != escaped {
			target := &url.URL{Path: clean, RawQuery: r.URL.RawQuery}
			http.Redirect(w, r, target.String(), http.StatusMovedPermanently)
			return
		}

		routePath := r.URL.Path
		if r.URL.RawPath != "" {
			segments := strings.Split(escaped, "/")
			for i, segment := range segments {
				// An encoded slash is part of the segment, not a path separator.
				if decoded, err := url.PathUnescape(segment); err == nil && !strings.Contains(decoded, "/") {
					segments[i] = decoded
				}
			}
			routePath = strings.Join(segments, "/")
		}
		chi.RouteContext(r.Context()).RoutePath = routePath
		next.ServeHTTP(w, r)
	})
}
