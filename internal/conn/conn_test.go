package conn

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// fakeDocker is the part of the Docker Engine API that exec uses.
func fakeDocker(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "iann-docker") // short: unix socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	execs := map[string][]string{}
	frame := func(w http.ResponseWriter, stream byte, s string) {
		h := make([]byte, 8)
		h[0] = stream
		binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
		_, _ = w.Write(append(h, s...))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"Version":"27.0.1"}`)) })
	mux.HandleFunc("GET /containers/{name}/json", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("name") {
		case "web":
			_, _ = w.Write([]byte(`{"State":{"Status":"running","Running":true},"Config":{"Image":"nginx"}}`))
		case "stopped":
			_, _ = w.Write([]byte(`{"State":{"Status":"exited","Running":false},"Config":{"Image":"nginx"}}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"No such container"}`))
		}
	})
	mux.HandleFunc("POST /containers/{name}/exec", func(w http.ResponseWriter, r *http.Request) {
		var spec struct {
			Cmd  []string
			User string
		}
		_ = json.NewDecoder(r.Body).Decode(&spec)
		switch r.PathValue("name") {
		case "web":
		case "stopped":
			w.WriteHeader(409)
			_, _ = w.Write([]byte(`{"message":"container is not running"}`))
			return
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"No such container"}`))
			return
		}
		id := "exec" + string(rune('a'+len(execs)))
		execs[id] = append(spec.Cmd, "user="+spec.User)
		_, _ = w.Write([]byte(`{"Id":"` + id + `"}`))
	})
	mux.HandleFunc("POST /exec/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
		cmd := execs[r.PathValue("id")]
		if len(cmd) >= 3 && strings.Contains(cmd[2], "IANN_OK") {
			frame(w, 1, "IANN_OK\n")
		} else {
			frame(w, 1, "out "+strings.Join(cmd, " ")+"\n")
			frame(w, 2, "some error\n")
		}
	})
	mux.HandleFunc("GET /exec/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		code := 0
		if c := execs[r.PathValue("id")]; len(c) >= 3 && strings.Contains(c[2], "exit 2") {
			code = 2
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ExitCode": code, "Running": false})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { srv.Close() })
	return "unix://" + sock
}

func TestDocker(t *testing.T) {
	sock := fakeDocker(t)
	m := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tgt := &config.ConnTarget{Type: "docker", Host: "web", Docker: &config.DockerTarget{Container: "web", User: "www", Socket: sock}}
	r, err := m.Run(ctx, tgt, "exit 2")
	if err != nil {
		t.Fatal(err)
	}
	if r.ExitCode != 2 || r.Stdout != "out /bin/sh -c exit 2 user=www\n" || r.Stderr != "some error\n" {
		t.Fatalf("%+v", r)
	}
	if _, err := m.Test(ctx, tgt); err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Diagnose(ctx, tgt) {
		if !s.OK {
			t.Fatalf("diagnose: %+v", s)
		}
	}
	for name, want := range map[string]string{"gone": "no container", "stopped": "is not running"} {
		tgt.Docker.Container = name
		_, err := m.Run(ctx, tgt, "true")
		if e, ok := err.(*status.ExecError); !ok || !strings.Contains(e.Msg, want) || e.Hint == "" {
			t.Errorf("%s: %#v", name, err)
		}
	}
	tgt.Docker.Container = "stopped"
	if d := m.Diagnose(ctx, tgt); d[len(d)-1].OK || !strings.Contains(d[len(d)-1].Hint, "docker start") {
		t.Errorf("diagnose stopped: %+v", d)
	}
	tgt.Docker.Socket = "unix:///nonexistent/docker.sock"
	_, err = m.Run(ctx, tgt, "true")
	if e, ok := err.(*status.ExecError); !ok || e.Kind != status.ErrConnDial || !strings.Contains(e.Hint, "Is Docker running") {
		t.Errorf("no socket: %#v", err)
	}
}

// fakeKubectl writes a kubectl that prints its arguments, and fails like
// kubectl for pods called missing and forbidden.
func fakeKubectl(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "kubectl")
	script := `#!/bin/sh
case "$*" in
  *" get pod "*) echo Running; exit 0 ;;
  *"exec missing"*) echo 'Error from server (NotFound): pods "missing" not found' >&2; exit 1 ;;
  *"exec forbidden"*) echo 'Error from server (Forbidden): pods "forbidden" is forbidden: User "x" cannot create resource "pods/exec"' >&2; exit 1 ;;
  *IANN_OK*) echo IANN_OK; exit 0 ;;
esac
echo "args: $*"
exit 4
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestKubectl(t *testing.T) {
	bin := fakeKubectl(t)
	m := New(nil)
	ctx := context.Background()
	tgt := &config.ConnTarget{Type: "kubectl", Kubectl: &config.KubectlTarget{Pod: "api-0", Namespace: "shop", Container: "app", Context: "lab", Kubeconfig: "/k", Binary: bin}}
	r, err := m.Run(ctx, tgt, "df -h")
	if err != nil {
		t.Fatal(err)
	}
	if r.ExitCode != 4 || strings.TrimSpace(r.Stdout) != "args: --kubeconfig /k --context lab --namespace shop exec api-0 --container app -- /bin/sh -c df -h" {
		t.Fatalf("%+v", r)
	}
	if _, err := m.Test(ctx, tgt); err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Diagnose(ctx, tgt) {
		if !s.OK {
			t.Fatalf("diagnose: %+v", s)
		}
	}
	for pod, kind := range map[string]string{"missing": status.ErrConnDial, "forbidden": status.ErrConnAuth} {
		tgt.Kubectl.Pod = pod
		_, err := m.Run(ctx, tgt, "true")
		if e, ok := err.(*status.ExecError); !ok || e.Kind != kind || e.Hint == "" {
			t.Errorf("%s: %#v", pod, err)
		}
	}
	tgt.Kubectl.Binary = filepath.Join(t.TempDir(), "no-kubectl")
	if _, err := m.Run(ctx, tgt, "true"); err == nil || !strings.Contains(err.(*status.ExecError).Hint, "Install kubectl") {
		t.Errorf("no binary: %v", err)
	}
}
