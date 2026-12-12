package gitwebhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"testing"
)

const secret = "phase2-secret"

func ghSig(body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func giteaSig(body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestParseGitHubPushCommit(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}`)
	h := http.Header{}
	h.Set("X-GitHub-Event", "push")
	h.Set("X-Hub-Signature-256", ghSig(body))
	ev, err := Parse("github", secret, h, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ev.Branch != "main" || ev.Version != "sha-abcdef1" || ev.Repo != "linjunhao1997/fastarch" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.CommitSHA != "abcdef1234567890" || ev.PayloadHash == "" {
		t.Fatalf("commit/hash = %+v", ev)
	}
}

func TestParseGitHubTag(t *testing.T) {
	body := []byte(`{"ref":"refs/tags/v2.0.0","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}`)
	h := http.Header{}
	h.Set("X-GitHub-Event", "push")
	h.Set("X-Hub-Signature-256", ghSig(body))
	ev, err := Parse("github", secret, h, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ev.Tag != "v2.0.0" || ev.Version != "v2.0.0" || ev.Branch != "" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestParseGitHubBadSignature(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}`)
	h := http.Header{}
	h.Set("X-GitHub-Event", "push")
	h.Set("X-Hub-Signature-256", "sha256=deadbeef")
	_, err := Parse("github", secret, h, body)
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseGitHubPing(t *testing.T) {
	body := []byte(`{"zen":"hello"}`)
	h := http.Header{}
	h.Set("X-GitHub-Event", "ping")
	h.Set("X-Hub-Signature-256", ghSig(body))
	ev, err := Parse("github", secret, h, body)
	if err != nil || ev.Kind != "ping" {
		t.Fatalf("event=%+v err=%v", ev, err)
	}
}

func TestParseGitLabPush(t *testing.T) {
	body := []byte(`{"object_kind":"push","ref":"refs/heads/main","after":"abcdef1234567890","project":{"path_with_namespace":"linjunhao1997/fastarch"}}`)
	h := http.Header{}
	h.Set("X-Gitlab-Event", "Push Hook")
	h.Set("X-Gitlab-Token", secret)
	ev, err := Parse("gitlab", secret, h, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ev.Provider != "gitlab" || ev.Branch != "main" || ev.Version != "sha-abcdef1" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestParseGitLabBadToken(t *testing.T) {
	body := []byte(`{"object_kind":"push","ref":"refs/heads/main","after":"abcdef1234567890","project":{"path_with_namespace":"linjunhao1997/fastarch"}}`)
	h := http.Header{}
	h.Set("X-Gitlab-Event", "Push Hook")
	h.Set("X-Gitlab-Token", "wrong")
	_, err := Parse("gitlab", secret, h, body)
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseGiteaPush(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"admin/fastarch"},"head_commit":{"id":"abcdef1234567890"}}`)
	h := http.Header{}
	h.Set("X-Gitea-Event", "push")
	h.Set("X-Gitea-Signature", giteaSig(body))
	ev, err := Parse("gitea", secret, h, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ev.Provider != ProviderGitea || ev.Branch != "main" || ev.Version != "sha-abcdef1" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.Repo != "admin/fastarch" || ev.CommitSHA != "abcdef1234567890" {
		t.Fatalf("repo/commit = %+v", ev)
	}
}

func TestParseGiteaTag(t *testing.T) {
	body := []byte(`{"ref":"refs/tags/v2.0.0","after":"abcdef1234567890","repository":{"full_name":"admin/fastarch"}}`)
	h := http.Header{}
	h.Set("X-Gitea-Event", "push")
	h.Set("X-Gitea-Signature", giteaSig(body))
	ev, err := Parse("gitea", secret, h, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ev.Tag != "v2.0.0" || ev.Version != "v2.0.0" || ev.Branch != "" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestParseGiteaBadSignature(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"admin/fastarch"}}`)
	h := http.Header{}
	h.Set("X-Gitea-Event", "push")
	h.Set("X-Gitea-Signature", "deadbeef")
	_, err := Parse("gitea", secret, h, body)
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseGiteaUnsupportedEvent(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"admin/fastarch"}}`)
	h := http.Header{}
	h.Set("X-Gitea-Event", "create")
	h.Set("X-Gitea-Signature", giteaSig(body))
	_, err := Parse("gitea", secret, h, body)
	if !errors.Is(err, ErrBadPayload) {
		t.Fatalf("err = %v", err)
	}
}

func TestDetectGiteaBeforeGitHubCompatibleHeaders(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main"}`)
	h := http.Header{}
	h.Set("X-Gitea-Event", "push")
	h.Set("X-Gitea-Signature", giteaSig(body))
	// Gitea 会同时下发 GitHub 兼容头，不能因此识别成 GitHub。
	h.Set("X-GitHub-Event", "push")
	h.Set("X-Hub-Signature-256", ghSig(body))
	r := &http.Request{Header: h}
	if got := Detect(r); got != ProviderGitea {
		t.Fatalf("Detect = %q want gitea", got)
	}
}

func TestParseMissingSecret(t *testing.T) {
	_, err := Parse("github", "", http.Header{}, []byte(`{}`))
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
}

func TestRepoMatches(t *testing.T) {
	cases := []struct {
		config, payload string
		want            bool
	}{
		{"github.com/linjunhao1997/fastarch", "linjunhao1997/fastarch", true},
		{"git@github.com:linjunhao1997/fastarch.git", "linjunhao1997/fastarch", true},
		{"https://github.com/linjunhao1997/fastarch", "linjunhao1997/fastarch", true},
		{"http://127.0.0.1:3000/admin/fastarch.git", "admin/fastarch", true},
		{"github.com/linjunhao1997/fastarch", "other/repo", false},
	}
	for _, c := range cases {
		if got := RepoMatches(c.config, c.payload); got != c.want {
			t.Fatalf("RepoMatches(%q,%q)=%v want %v", c.config, c.payload, got, c.want)
		}
	}
}

func TestMatchBranch(t *testing.T) {
	cases := []struct {
		filter, branch string
		want           bool
	}{
		{"main", "main", true},
		{"main,release", "release", true},
		{"*", "feature/x", true},
		{"main", "dev", false},
		{"", "main", true},
	}
	for _, c := range cases {
		if got := MatchBranch(c.filter, c.branch); got != c.want {
			t.Fatalf("MatchBranch(%q,%q)=%v want %v", c.filter, c.branch, got, c.want)
		}
	}
}

func TestValidVersion(t *testing.T) {
	for _, v := range []string{"v2.0.0", "1.0.0", "sha-abcdef1"} {
		if !ValidVersion(v) {
			t.Fatalf("expected valid: %s", v)
		}
	}
	for _, v := range []string{"", "v 2", "版本"} {
		if ValidVersion(v) {
			t.Fatalf("expected invalid: %s", v)
		}
	}
}
