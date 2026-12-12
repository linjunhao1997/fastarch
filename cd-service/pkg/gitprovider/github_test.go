package gitprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGitHubListReposAndBranches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/repos":
			if r.Header.Get("Authorization") != "Bearer token" {
				t.Fatalf("missing auth header")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{"full_name":"owner/api","name":"api","clone_url":"https://github.com/owner/api.git","html_url":"https://github.com/owner/api","default_branch":"main","private":true,"description":"backend"},
				{"full_name":"owner/web","name":"web","clone_url":"https://github.com/owner/web.git","html_url":"https://github.com/owner/web","default_branch":"develop","private":false,"description":"frontend"}
			]`))
		case "/repos/owner/api":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"default_branch":"main"}`))
		case "/repos/owner/api/branches":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{"name":"main","protected":true,"commit":{"sha":"aaa"}},
				{"name":"dev","protected":false,"commit":{"sha":"bbb"}}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	g := NewGitHub(srv.URL, "token", 2*time.Second)
	repos, more, err := g.ListRepos(context.Background(), "web", 50)
	if err != nil {
		t.Fatalf("list repos: %v", err)
	}
	if more || len(repos) != 1 || repos[0].FullName != "owner/web" {
		t.Fatalf("repos=%+v more=%v", repos, more)
	}

	branches, def, err := g.ListBranches(context.Background(), "https://127.0.0.1/owner/api.git", "", 50)
	if err != nil {
		t.Fatalf("list branches: %v", err)
	}
	if def != "main" || len(branches) != 2 || branches[0].Name != "main" || !branches[0].IsDefault {
		t.Fatalf("branches=%+v def=%s", branches, def)
	}
}

func TestGitHubListReposQueryNoMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"full_name":"owner/api","name":"api","clone_url":"https://github.com/owner/api.git","default_branch":"main"}]`))
	}))
	defer srv.Close()
	g := NewGitHub(srv.URL, "token", 2*time.Second)
	repos, _, err := g.ListRepos(context.Background(), "no-such", 50)
	if err != nil {
		t.Fatalf("list repos: %v", err)
	}
	if len(repos) != 0 {
		t.Fatalf("expected no repos, got %+v", repos)
	}
}

func TestParseLSRemote(t *testing.T) {
	raw := strings.Join([]string{
		"ref: refs/heads/main\tHEAD",
		"1111111111111111111111111111111111111111\tHEAD",
		"1111111111111111111111111111111111111111\trefs/heads/main",
		"2222222222222222222222222222222222222222\trefs/heads/dev",
	}, "\n")
	items, def := parseLSRemote(raw, "", 10)
	if def != "main" || len(items) != 2 || items[0].Name != "main" || !items[0].IsDefault {
		t.Fatalf("items=%+v def=%s", items, def)
	}
	if items[1].Name != "dev" || items[1].CommitSHA == "" {
		t.Fatalf("items=%+v", items)
	}
}
