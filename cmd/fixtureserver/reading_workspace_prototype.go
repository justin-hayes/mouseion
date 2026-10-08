package main

// THROWAWAY: inject comparison assets into the real fixture pages. This wrapper
// is not linked into cmd/server, and refuses all non-authentication mutations.
import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
)

func readingWorkspacePrototype(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.URL.Path != "/login" && r.URL.Path != "/logout" {
			http.Error(w, "Throwaway prototype: changes and uploads are disabled.", http.StatusForbidden)
			return
		}
		recorder := httptest.NewRecorder()
		next.ServeHTTP(recorder, r)
		body := recorder.Body.Bytes()
		if strings.Contains(recorder.Header().Get("Content-Type"), "text/html") {
			body = bytes.Replace(body, []byte("</head>"), []byte(`<link rel="stylesheet" href="/static/reading-workspace-prototype.css"><script defer src="/static/reading-workspace-prototype.js"></script></head>`), 1)
		}
		for key, values := range recorder.Header() {
			if key != "Content-Length" {
				w.Header()[key] = values
			}
		}
		w.WriteHeader(recorder.Code)
		if _, err := w.Write(body); err != nil {
			log.Printf("write prototype response: %v", err)
		}
	})
}
