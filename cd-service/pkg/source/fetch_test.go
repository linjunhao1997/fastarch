package source

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestGitFetcherClonesBranchAndChecksOutCommit(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init")
	gitRun(t, repo, "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "-c", "user.email=test@example.com", "-c", "user.name=test", "commit", "-m", "one")
	first := gitRun(t, repo, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(repo, "app.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "-c", "user.email=test@example.com", "-c", "user.name=test", "commit", "-m", "two")

	f := NewGitFetcher(t.TempDir(), "git", 1, "", "")
	res, err := f.Fetch(context.Background(), Spec{
		RepoURL: "file:///" + strings.ReplaceAll(repo, `\`, "/"), Ref: "main", CommitSHA: first, Pipeline: "demo", RunID: 7,
	})
	if err != nil {
		t.Fatalf("fetch: %v\n%s", err, res.Log)
	}
	defer func() { _ = f.Cleanup(res.Dir) }()
	if res.CommitSHA != first {
		t.Fatalf("commit=%s want %s", res.CommitSHA, first)
	}
	body, err := os.ReadFile(filepath.Join(res.Dir, "app.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(body)) != "one" {
		t.Fatalf("app.txt=%q want first commit content", body)
	}
	if !strings.Contains(res.Log, "[source]") || !strings.Contains(res.Log, first) {
		t.Fatalf("log missing source summary: %s", res.Log)
	}
}

func TestNormalizeRepoURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"github.com/acme/demo", "https://github.com/acme/demo", true},
		{"https://github.com/acme/demo.git", "https://github.com/acme/demo.git", true},
		{"git@github.com:acme/demo.git", "git@github.com:acme/demo.git", true},
		{"ssh://git@github.com/acme/demo.git", "ssh://git@github.com/acme/demo.git", true},
		{"file:///D:/fastarch", "file:///D:/fastarch", true},
		{"D:\\fastarch", "", false},
		{"--upload-pack=evil", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, err := NormalizeRepoURL(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Fatalf("NormalizeRepoURL(%q)=(%q,%v) want (%q,ok=%v)", tc.in, got, err, tc.want, tc.ok)
		}
	}
}

func TestRepoWithToken(t *testing.T) {
	cases := []struct {
		repo, token, want string
	}{
		{"https://github.com/acme/demo.git", "t0k", "https://x-access-token:t0k@github.com/acme/demo.git"},
		// 自建 Gitea 常用 http，Token 也要注入，否则私有仓库 clone 会 401。
		{"http://127.0.0.1:3000/admin/fastarch.git", "t0k", "http://x-access-token:t0k@127.0.0.1:3000/admin/fastarch.git"},
		{"git@github.com:acme/demo.git", "t0k", "git@github.com:acme/demo.git"},
		{"https://github.com/acme/demo.git", "", "https://github.com/acme/demo.git"},
	}
	for _, tc := range cases {
		if got := repoWithToken(tc.repo, tc.token); got != tc.want {
			t.Fatalf("repoWithToken(%q)=%q want %q", tc.repo, got, tc.want)
		}
	}
}

func TestGitEnvBypassesProxyForRepoHost(t *testing.T) {
	t.Setenv("NO_PROXY", "example.com")
	env := gitEnv("http://127.0.0.1:3000/admin/fastarch.git")
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "NO_PROXY=example.com,127.0.0.1,localhost,::1") {
		t.Fatalf("NO_PROXY 未合并仓库主机：%v", env)
	}
	if !strings.Contains(joined, "no_proxy=example.com,127.0.0.1,localhost,::1") {
		t.Fatalf("no_proxy 未同步：%v", env)
	}
	if !strings.Contains(joined, "GIT_TERMINAL_PROMPT=0") {
		t.Fatalf("缺少 GIT_TERMINAL_PROMPT：%v", env)
	}
}

func TestRepoHost(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:3000/admin/fastarch.git": "127.0.0.1",
		"https://gitea.example.com/a/b.git":        "gitea.example.com",
		"git@github.com:acme/demo.git":             "github.com",
	}
	for in, want := range cases {
		if got := repoHost(in); got != want {
			t.Fatalf("repoHost(%q)=%q want %q", in, got, want)
		}
	}
}

func TestGitFetcherRejectsBadRef(t *testing.T) {
	f := NewGitFetcher(t.TempDir(), "git", 1, "", "")
	_, err := f.Fetch(context.Background(), Spec{RepoURL: "https://example.com/a/b", Ref: "--evil", Pipeline: "x", RunID: 1})
	if err == nil || !strings.Contains(err.Error(), "引用不合法") {
		t.Fatalf("err=%v", err)
	}
}
