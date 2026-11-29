package registry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVersionFetcherResolveConstraint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/go":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"version": "go1.27.3", "stable": true},
				{"version": "go1.24.1", "stable": true},
			})
		case "/node":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"version": "v23.5.0", "lts": false},
				{"version": "v22.12.0", "lts": "Jod"},
			})
		}
	}))
	defer srv.Close()

	vf := NewVersionFetcher()
	vf.Endpoints["go"] = srv.URL + "/go"
	vf.Endpoints["node"] = srv.URL + "/node"

	gotGo, err := vf.ResolveConstraint(context.Background(), "go", "^1.24.0")
	if err != nil || gotGo != "1.27.3" {
		t.Fatalf("ResolveConstraint go: got %q, err=%v", gotGo, err)
	}

	gotLTS, err := vf.ResolveConstraint(context.Background(), "node", "lts")
	if err != nil || gotLTS != "22.12.0" {
		t.Fatalf("ResolveConstraint node lts: got %q, err=%v", gotLTS, err)
	}
}
