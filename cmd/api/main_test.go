package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/polarfoxDev/marina/internal/peer"
)

// A nodeUrl that isn't a configured peer must be rejected before any request
// leaves the server: fetching from a peer logs in with the auth password.
func TestGetJobLogsRejectsUnknownNodeURL(t *testing.T) {
	var hits int
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer evil.Close()

	cases := []struct {
		name       string
		peerClient *peer.Client
	}{
		{"no peers configured", nil},
		{"not in peer list", peer.NewClient([]string{"http://marina-node2:8080"}, "")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := chi.NewRouter()
			r.Get("/api/logs/job/{id}", handleGetJobLogs(nil, tc.peerClient))

			req := httptest.NewRequest(http.MethodGet, "/api/logs/job/1?nodeUrl="+url.QueryEscape(evil.URL), nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
		})
	}

	if hits != 0 {
		t.Fatalf("unknown node was contacted %d time(s)", hits)
	}
}
