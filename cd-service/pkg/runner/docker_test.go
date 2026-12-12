package runner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cd-service/pkg/runtime/docker"
)

// fakeEngine 模拟 Docker Engine 的 /build、/containers/create、/containers/{id}/start。
type fakeEngine struct {
	t             *testing.T
	buildTag      string
	buildArgs     string
	created       map[string]any
	createName    string
	started       string
	removed       string
	removedForced string
	stopped       string
}

func (f *fakeEngine) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/build", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			f.t.Errorf("build method = %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/x-tar" {
			f.t.Errorf("build content-type = %q", ct)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Fatalf("read build body: %v", err)
		}
		if len(body) == 0 {
			f.t.Error("build context is empty")
		}
		f.buildTag = r.URL.Query().Get("t")
		f.buildArgs = r.URL.Query().Get("buildargs")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stream":"Step 1/2 : FROM nginx\n"}` + "\n"))
		_, _ = w.Write([]byte(`{"aux":{"ID":"sha256:deadbeef"}}` + "\n"))
	})
	mux.HandleFunc("/containers/create", func(w http.ResponseWriter, r *http.Request) {
		f.createName = r.URL.Query().Get("name")
		if err := json.NewDecoder(r.Body).Decode(&f.created); err != nil {
			f.t.Fatalf("decode create body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Id":"container-1"}`))
	})
	mux.HandleFunc("/containers/container-1/start", func(w http.ResponseWriter, r *http.Request) {
		f.started = "container-1"
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/containers/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/containers/")
		switch {
		case strings.HasSuffix(path, "/start") && r.Method == http.MethodPost:
			f.started = strings.TrimSuffix(path, "/start")
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(path, "/stop") && r.Method == http.MethodPost:
			f.stopped = strings.TrimSuffix(path, "/stop")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete:
			f.removed = path
			f.removedForced = r.URL.Query().Get("force")
			w.WriteHeader(http.StatusNoContent)
		default:
			f.t.Errorf("unexpected container call: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	return mux
}

func newFakeRunner(t *testing.T) (*DockerRunner, *fakeEngine) {
	t.Helper()
	fe := &fakeEngine{t: t}
	srv := httptest.NewServer(fe.handler())
	t.Cleanup(srv.Close)
	client, err := docker.New(srv.URL)
	if err != nil {
		t.Fatalf("docker.New: %v", err)
	}
	return NewDockerRunner(client, t.TempDir(), time.Minute), fe
}

func TestDockerRunnerBuildUsesTarContext(t *testing.T) {
	r, fe := newFakeRunner(t)
	ctxDir := filepath.Join(r.WorkDir, "app")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "Dockerfile"), []byte("FROM nginx\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	logs, err := r.Build(context.Background(), BuildSpec{Image: "airepo/app", ContextDir: "app", Version: "1.0.3"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if fe.buildTag != "airepo/app:1.0.3" {
		t.Errorf("build tag = %q", fe.buildTag)
	}
	if !strings.Contains(fe.buildArgs, `"APP_VERSION":"1.0.3"`) {
		t.Errorf("buildargs = %q", fe.buildArgs)
	}
	if !strings.Contains(logs, "镜像已写入 Docker：airepo/app:1.0.3") {
		t.Errorf("logs missing image line: %s", logs)
	}
}

func TestDockerRunnerBuildMissingContext(t *testing.T) {
	r, _ := newFakeRunner(t)
	if _, err := r.Build(context.Background(), BuildSpec{Image: "airepo/app", ContextDir: "nope"}); err == nil {
		t.Fatal("expected error for missing context")
	}
}

func TestDockerRunnerDeployPublishesPortOnLoopback(t *testing.T) {
	r, fe := newFakeRunner(t)
	logs, err := r.Deploy(context.Background(), DeploySpec{
		ContainerName: "cicd-app-dev",
		Image:         "airepo/app:1.0.3",
		HostPort:      18098,
		ContainerPort: 80,
		Version:       "1.0.3",
	})
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	if fe.removedForced != "1" {
		t.Errorf("expected force remove of old container, got %q", fe.removedForced)
	}
	if fe.createName != "cicd-app-dev" {
		t.Errorf("create name = %q", fe.createName)
	}
	if fe.started != "container-1" {
		t.Errorf("started = %q", fe.started)
	}
	hostConfig, _ := fe.created["HostConfig"].(map[string]any)
	bindings, _ := hostConfig["PortBindings"].(map[string]any)
	if _, ok := bindings["80/tcp"]; !ok {
		t.Fatalf("port bindings = %v", bindings)
	}
	raw, _ := json.Marshal(bindings["80/tcp"])
	if !strings.Contains(string(raw), `"HostIp":"127.0.0.1"`) || !strings.Contains(string(raw), `"HostPort":"18098"`) {
		t.Errorf("binding = %s", raw)
	}
	env, _ := fe.created["Env"].([]any)
	if len(env) != 1 || env[0] != "APP_VERSION=1.0.3" {
		t.Errorf("env = %v", fe.created["Env"])
	}
	if !strings.Contains(logs, "[deploy] 已启动 cicd-app-dev") {
		t.Errorf("logs = %s", logs)
	}
}

func TestDockerRunnerStopContainer(t *testing.T) {
	r, fe := newFakeRunner(t)
	if err := r.StopContainer(context.Background(), "cicd-app-dev"); err != nil {
		t.Fatalf("StopContainer: %v", err)
	}
	if fe.removed != "cicd-app-dev" {
		t.Errorf("removed = %q", fe.removed)
	}
}
