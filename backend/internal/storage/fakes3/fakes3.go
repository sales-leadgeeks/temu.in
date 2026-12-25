// Package fakes3 is a tiny S3 server for tests.
package fakes3

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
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
			} else if r.URL.Query().Has("list-type") {
				io.WriteString(w, list(objects, r.URL.Query().Get("prefix")))
			}
			return
		}
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("X-Amz-Decoded-Content-Length") != "" {
				body = unframe(body)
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

// unframe joins the signed chunks of an upload: a line with the size in hex and
// the signature, the data, a line end, and so on until a chunk of size zero.
func unframe(body []byte) (out []byte) {
	for {
		head, rest, ok := bytes.Cut(body, []byte("\r\n"))
		size, _, _ := strings.Cut(string(head), ";")
		n, err := strconv.ParseInt(size, 16, 64)
		if !ok || err != nil || n == 0 || int(n) > len(rest) {
			return out
		}
		out = append(out, rest[:n]...)
		body = bytes.TrimPrefix(rest[n:], []byte("\r\n"))
	}
}

func list(objects map[string]string, prefix string) string {
	var out strings.Builder
	out.WriteString("<ListBucketResult><IsTruncated>false</IsTruncated>")
	for _, key := range slices.Sorted(maps.Keys(objects)) {
		if strings.HasPrefix(key, prefix) {
			fmt.Fprintf(&out, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", html.EscapeString(key), len(objects[key]))
		}
	}
	out.WriteString("</ListBucketResult>")
	return out.String()
}
