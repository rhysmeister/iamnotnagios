package web

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A client on the update stream with an API token stays connected past the
// keep-alive check, and is cut off when the token is revoked.
func TestStreamWithToken(t *testing.T) {
	old := streamPing
	streamPing = 200 * time.Millisecond
	defer func() { streamPing = old }()
	a := newAPIEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", a.ts.URL+"/api/stream", nil)
	req.Header.Set("Authorization", "Bearer "+a.viewer)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	pings := 0
	deadline := time.After(3 * time.Second)
	for pings < 3 {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatalf("stream closed after %d keep-alives", pings)
			}
			if strings.HasPrefix(l, "event: logout") {
				t.Fatal("a valid token was signed out")
			}
			if l == ": ping" {
				pings++
			}
		case <-deadline:
			t.Fatalf("only %d keep-alives", pings)
		}
	}
	for _, tok := range a.s.Users.Tokens("watcher") {
		a.s.Users.RevokeToken(tok.ID, "watcher")
	}
	for l := range lines {
		if strings.HasPrefix(l, "event: logout") {
			return
		}
	}
	t.Error("a revoked token was not cut off")
}
