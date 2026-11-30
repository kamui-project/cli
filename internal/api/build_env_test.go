package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildEnvEdit(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		changes                       map[string]bool
		revision, conflict, put, fail bool
	}{
		{"list", nil, false, false, false, false},
		{"toggle", map[string]bool{"A": true, "B": false}, true, false, true, false},
		{"unchanged", map[string]bool{"A": false}, true, false, false, false},
		{"unknown", map[string]bool{"MISSING": true}, true, false, false, true},
		{"old API", map[string]bool{"A": true}, false, false, false, true},
		{"conflict", map[string]bool{"A": true}, true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == "/api/apps/app/edit" {
					revision := ""
					if tc.revision {
						revision = `,"updated_at":"2026-01-01T12:00:00Z"`
					}
					fmt.Fprintf(w, `{"project_id":"project","app_type":"dynamic","deploy_type":"github","replicas":2,"repository_branch":"release","database_id":"db","start_command":"run","env_vars":{"A":"dummy-never-copy","B":"","C":""},"build_env_vars":{"A":false,"B":true,"C":true}%s}`, revision)
					return
				}
				if r.Method != "PUT" || r.URL.Path != "/api/apps/app" {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					return
				}
				writes++
				data, _ := io.ReadAll(r.Body)
				var req struct {
					githubAppSettings
					Env      map[string]string `json:"env_vars"`
					Flags    map[string]bool   `json:"build_env_vars"`
					Revision string            `json:"expected_updated_at"`
				}
				if err := json.Unmarshal(data, &req); err != nil {
					t.Error(err)
					return
				}
				if strings.Contains(string(data), "dummy-never-copy") || len(req.Env) != 3 || req.Env["A"] != "" || len(req.Flags) != len(tc.changes) || !req.Flags["A"] || req.Revision != "2026-01-01T12:00:00Z" || req.Branch != "release" || req.StartCommand != "run" || req.DatabaseID == nil || *req.DatabaseID != "db" || req.Replicas != 2 {
					t.Error("incorrect masked conditional update")
				}
				if tc.conflict {
					w.WriteHeader(http.StatusConflict)
				}
			}))
			defer srv.Close()
			state, changed, err := NewClient(srv.URL, "dummy").BuildEnv(context.Background(), "app", tc.changes)
			if (err != nil) != tc.fail || (writes == 1) != tc.put || writes > 1 || changed != (tc.put && !tc.fail) {
				t.Fatalf("changed=%v writes=%d err=%v", changed, writes, err)
			}
			if err == nil && (len(state) != 3 || !state["C"] || state["A"] != changed) {
				t.Fatalf("state %v", state)
			}
		})
	}
}
