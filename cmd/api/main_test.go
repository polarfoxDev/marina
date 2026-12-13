package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/polarfoxDev/marina/internal/database"
	"github.com/polarfoxDev/marina/internal/model"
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

func TestGetMeshReportsLocalAndPeerNodes(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "marina.db"))
	if err != nil {
		t.Fatalf("init db: %v", err)
	}
	defer db.Close()
	if err := db.AddOrUpdateSchedules(context.Background(), map[model.InstanceID]model.InstanceBackupSchedule{
		"local-s3": {InstanceID: "local-s3", ScheduleCron: "0 2 * * *", Targets: []model.BackupTarget{{ID: "volume:data"}}},
	}); err != nil {
		t.Fatalf("add schedules: %v", err)
	}

	online := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/info":
			w.Write([]byte(`{"nodeName":"node2","version":"1.2.3"}`))
		case "/api/schedules/":
			if r.Header.Get("X-Marina-Mesh") != "true" {
				t.Errorf("peer schedules requested without X-Marina-Mesh header")
			}
			w.Write([]byte(`[{"instanceId":"remote-s3","targetIds":["db:pg"]}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer online.Close()
	offline := httptest.NewServer(http.NotFoundHandler())
	offlineURL := offline.URL
	offline.Close()

	peers := peer.NewClient([]string{online.URL, offlineURL}, "")
	rec := httptest.NewRecorder()
	handleGetMesh(db, peers, "node1")(rec, httptest.NewRequest(http.MethodGet, "/api/mesh", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}

	var resp struct{ Nodes []MeshNode }
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Nodes) != 3 {
		t.Fatalf("got %d nodes, want 3", len(resp.Nodes))
	}
	local, up, down := resp.Nodes[0], resp.Nodes[1], resp.Nodes[2]
	if !local.Local || !local.Online || local.NodeName != "node1" || len(local.Instances) != 1 || local.Instances[0].InstanceID != "local-s3" {
		t.Errorf("unexpected local node: %+v", local)
	}
	if !up.Online || up.NodeName != "node2" || up.Version != "1.2.3" || len(up.Instances) != 1 || up.Instances[0].InstanceID != "remote-s3" {
		t.Errorf("unexpected online peer: %+v", up)
	}
	if down.Online || down.Error == "" || down.NodeURL != offlineURL || down.Instances == nil {
		t.Errorf("unexpected offline peer: %+v", down)
	}
}
