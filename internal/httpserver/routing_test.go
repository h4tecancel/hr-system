package httpserver

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestCanonicalPath(t *testing.T) {
	router := chi.NewRouter()
	router.Use(CanonicalPath)
	Get(router, "/employees/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Test-ID", r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	for _, tc := range []struct {
		method, target string
		status         int
		location, id   string
	}{
		{"GET", "/employees/7", 204, "", "7"},
		{"HEAD", "/employees/%37", 204, "", "7"},
		{"GET", "/employees/7%2F8", 204, "", "7%2F8"},
		{"GET", "//employees/./7?sort=recent", 301, "/employees/7?sort=recent", ""},
		{"OPTIONS", "*", 404, "", ""},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(tc.method, tc.target, nil))
			if res.Code != tc.status || res.Header().Get("Location") != tc.location || res.Header().Get("Test-ID") != tc.id {
				t.Fatalf("status = %d, headers = %v", res.Code, res.Header())
			}
		})
	}
}

func TestServeReturnsBindError(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err := Serve(t.Context(), "test API", listener.Addr().String(), http.NotFoundHandler()); err == nil {
		t.Fatal("Serve unexpectedly bound an occupied port")
	}
}

func TestServeShutsDownOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Serve(ctx, "test API", "127.0.0.1:0", http.NotFoundHandler()); err != nil {
		t.Fatalf("Serve returned a shutdown error: %v", err)
	}
}
