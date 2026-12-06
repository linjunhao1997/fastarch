package gitprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGiteaListReposAndBranches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token token" {
			t.Fatalf("missing token header")
		}
		switch r.URL.Path {
		case "/api/v1/user/repos":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{"full_name":"admin/fastarch","name":"fastarch","clone_url":"http://127.0.0.1:3000/admin/fastarch.git","html_url":"http://127.0.0.1:3000/admin/fastarch","default_branch":"main","private":true,"description":"fastarch"}
			]`))
		case "/api/v1/repos/admin/fastarch":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"default_branch":"main"}`))
		case "/api/v1/repos/admin/fastarch/branches":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{"name":"main","protected":true,"commit":{"id":"aaa"}},
				{"name":"feat/0-cd-control-plane","protected":false,"commit":{"id":"bbb"}}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	g := NewGitea(srv.URL, "token", 2*time.Second)
	repos, more, err := g.ListRepos(context.Background(), "fast", 50)
	if err != nil {
		t.Fatalf("list repos: %v", err)
	}
	if more || len(repos) != 1 || repos[0].FullName != "admin/fastarch" {
		t.Fatalf("repos=%+v more=%v", repos, more)
	}

	branches, def, err := g.ListBranches(context.Background(), "http://127.0.0.1:3000/admin/fastarch.git", "", 50)
	if err != nil {
		t.Fatalf("list branches: %v", err)
	}
	if def != "main" || len(branches) != 2 || branches[0].Name != "main" || !branches[0].IsDefault {
		t.Fatalf("branches=%+v def=%s", branches, def)
	}
	if branches[1].CommitSHA != "bbb" {
		t.Fatalf("commit sha=%q", branches[1].CommitSHA)
	}
}

func TestGiteaAPIPathNormalization(t *testing.T) {
	g := NewGitea("http://127.0.0.1:3000", "token", time.Second)
	if g.apiBase != "http://127.0.0.1:3000/api/v1" {
		t.Fatalf("apiBase=%q", g.apiBase)
	}
	g = NewGitea("http://127.0.0.1:3000/api/v1/", "token", time.Second)
	if g.apiBase != "http://127.0.0.1:3000/api/v1" {
		t.Fatalf("apiBase=%q", g.apiBase)
	}
}
