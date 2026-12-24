// Package fakes3 is a tiny S3 server for tests.
package fakes3

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// New starts a server that speaks just enough of the protocol for one bucket
// and returns its origin. It stops with the test.
func New(t testing.TB) string {
	var mu sync.Mutex
	objects := map[string]string{}
	bucket := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if key == "" {
			if r.Method == http.MethodPut {
				bucket = true
			} else if !bucket {
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if n, err := strconv.Atoi(r.Header.Get("X-Amz-Decoded-Content-Length")); err == nil {
				_, chunk, _ := strings.Cut(string(body), "\r\n") // signed chunk framing
				body = []byte(chunk[:n])
			}
			objects[key] = string(body)
			w.Header().Set("ETag", `"x"`)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			body, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("ETag", `"x"`)
			w.Header().Set("Last-Modified", "Mon, 07 Jan 2030 01:00:00 GMT")
			io.WriteString(w, body)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
