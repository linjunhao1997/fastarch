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

	f := NewGitFetcher(t.TempDir(), "git", 1, "")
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

func TestGitFetcherRejectsBadRef(t *testing.T) {
	f := NewGitFetcher(t.TempDir(), "git", 1, "")
	_, err := f.Fetch(context.Background(), Spec{RepoURL: "https://example.com/a/b", Ref: "--evil", Pipeline: "x", RunID: 1})
	if err == nil || !strings.Contains(err.Error(), "引用不合法") {
		t.Fatalf("err=%v", err)
	}
}
