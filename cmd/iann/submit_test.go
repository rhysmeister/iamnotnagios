package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCmdSubmit(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/v1/results" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		if got["key"] == "db01/nope" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"unknown service \"db01/nope\""}`))
			return
		}
		_, _ = w.Write([]byte(`{"accepted":1,"results":[{"key":"db01/backup","status":"CRITICAL"}]}`))
	}))
	defer srv.Close()
	t.Setenv("IANN_URL", srv.URL+"/")
	t.Setenv("IANN_TOKEN", "iann_test")
	if err := cmdSubmit([]string{"db01/backup", "CRITICAL", "backup failed | size=0B"}); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer iann_test" || got["key"] != "db01/backup" || got["status"] != "CRITICAL" || got["output"] != "backup failed | size=0B" {
		t.Errorf("sent %v with %q", got, auth)
	}
	if err := cmdSubmit([]string{"db01/nope", "0"}); err == nil || !strings.Contains(err.Error(), `unknown service "db01/nope" (HTTP 404)`) {
		t.Errorf("error: %v", err)
	}
	if err := cmdSubmit([]string{"db01/backup"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("usage: %v", err)
	}
	t.Setenv("IANN_TOKEN", "")
	if err := cmdSubmit([]string{"db01/backup", "0"}); err == nil || !strings.Contains(err.Error(), "IANN_TOKEN") {
		t.Errorf("no token: %v", err)
	}
}
