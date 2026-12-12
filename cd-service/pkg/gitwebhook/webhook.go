package gitwebhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

var (
	ErrBadSignature        = errors.New("bad signature")
	ErrNotConfigured       = errors.New("webhook not configured")
	ErrUnsupportedProvider = errors.New("unsupported provider")
	ErrBadPayload          = errors.New("bad payload")
)

var versionRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

type Provider string

const (
	ProviderGitHub Provider = "github"
	ProviderGitLab Provider = "gitlab"
	ProviderGitea  Provider = "gitea"
)

// Event 是验签并解析后的统一 Webhook 事件。
type Event struct {
	Provider    Provider `json:"provider"`
	Kind        string   `json:"kind"` // push | ping
	Repo        string   `json:"repo"`
	Ref         string   `json:"ref"`
	Branch      string   `json:"branch"`
	Tag         string   `json:"tag"`
	CommitSHA   string   `json:"commit_sha"`
	Version     string   `json:"version"`
	PayloadHash string   `json:"payload_hash"`
}

// Detect 根据 Git 平台请求头识别来源。Gitea 会同时发 GitHub 兼容头，
// 因此必须先判断 X-Gitea-Event / X-Gitea-Signature，避免被误判成 GitHub。
func Detect(r *http.Request) Provider {
	switch {
	case r.Header.Get("X-Gitea-Event") != "" || r.Header.Get("X-Gitea-Signature") != "":
		return ProviderGitea
	case r.Header.Get("X-Gitlab-Token") != "" || r.Header.Get("X-Gitlab-Event") != "":
		return ProviderGitLab
	case r.Header.Get("X-GitHub-Event") != "" || r.Header.Get("X-Hub-Signature-256") != "":
		return ProviderGitHub
	default:
		return ""
	}
}

// Parse 校验来源签名并解析为 Event。secret 为空时拒绝，避免未配置的流水线被任意触发。
func Parse(provider Provider, secret string, headers http.Header, body []byte) (*Event, error) {
	if secret == "" {
		return nil, ErrNotConfigured
	}
	switch provider {
	case ProviderGitHub:
		if err := verifyGitHub(secret, headers, body); err != nil {
			return nil, err
		}
	case ProviderGitLab:
		if !hmac.Equal([]byte(headers.Get("X-Gitlab-Token")), []byte(secret)) {
			return nil, ErrBadSignature
		}
	case ProviderGitea:
		if err := verifyGitea(secret, headers, body); err != nil {
			return nil, err
		}
	default:
		return nil, ErrUnsupportedProvider
	}

	ev := &Event{Provider: provider, PayloadHash: hashHex(body)}
	switch provider {
	case ProviderGitHub:
		switch headers.Get("X-GitHub-Event") {
		case "ping":
			ev.Kind = "ping"
			return ev, nil
		case "push":
			ev.Kind = "push"
		default:
			return nil, ErrBadPayload
		}
		var p githubPayload
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, ErrBadPayload
		}
		ev.Ref = p.Ref
		ev.Repo = p.Repository.FullName
		ev.CommitSHA = p.After
		if ev.CommitSHA == "" {
			ev.CommitSHA = p.HeadCommit.ID
		}
	case ProviderGitLab:
		var p gitlabPayload
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, ErrBadPayload
		}
		if p.ObjectKind == "ping" {
			ev.Kind = "ping"
			return ev, nil
		}
		if p.ObjectKind != "push" {
			return nil, ErrBadPayload
		}
		ev.Kind = "push"
		ev.Ref = p.Ref
		ev.Repo = p.Project.PathWithNamespace
		ev.CommitSHA = p.After
		if ev.CommitSHA == "" {
			ev.CommitSHA = p.CheckoutSHA
		}
	case ProviderGitea:
		event := strings.ToLower(strings.TrimSpace(headers.Get("X-Gitea-Event")))
		switch event {
		case "ping":
			ev.Kind = "ping"
			return ev, nil
		case "", "push":
			ev.Kind = "push"
		default:
			return nil, ErrBadPayload
		}
		var p giteaPayload
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, ErrBadPayload
		}
		ev.Ref = p.Ref
		ev.Repo = p.Repository.FullName
		ev.CommitSHA = p.After
		if ev.CommitSHA == "" {
			ev.CommitSHA = p.HeadCommit.ID
		}
	default:
		return nil, ErrUnsupportedProvider
	}
	fillRef(ev)
	return ev, nil
}

func fillRef(ev *Event) {
	switch {
	case strings.HasPrefix(ev.Ref, "refs/tags/"):
		ev.Tag = strings.TrimPrefix(ev.Ref, "refs/tags/")
		if ValidVersion(ev.Tag) {
			ev.Version = ev.Tag
		}
	case strings.HasPrefix(ev.Ref, "refs/heads/"):
		ev.Branch = strings.TrimPrefix(ev.Ref, "refs/heads/")
	}
	if ev.Version == "" && len(ev.CommitSHA) >= 7 && !allZero(ev.CommitSHA) {
		ev.Version = "sha-" + ev.CommitSHA[:7]
	}
}

func allZero(s string) bool {
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return len(s) > 0
}

func verifyGitHub(secret string, headers http.Header, body []byte) error {
	sig := headers.Get("X-Hub-Signature-256")
	if !strings.HasPrefix(sig, "sha256=") {
		return ErrBadSignature
	}
	want, err := hex.DecodeString(strings.TrimPrefix(sig, "sha256="))
	if err != nil {
		return ErrBadSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(want, mac.Sum(nil)) {
		return ErrBadSignature
	}
	return nil
}

func verifyGitea(secret string, headers http.Header, body []byte) error {
	sig := strings.TrimSpace(headers.Get("X-Gitea-Signature"))
	// Gitea 官方签名是裸 hex；兼容部分代理/版本带 sha256= 前缀的写法。
	sig = strings.TrimPrefix(sig, "sha256=")
	if sig == "" {
		return ErrBadSignature
	}
	want, err := hex.DecodeString(sig)
	if err != nil {
		return ErrBadSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(want, mac.Sum(nil)) {
		return ErrBadSignature
	}
	return nil
}

func hashHex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// ValidVersion 与 release 的版本白名单保持一致，避免非法 tag 进入发布。
func ValidVersion(v string) bool {
	return versionRe.MatchString(v)
}

// RepoMatches 兼容 https/ssh 两种 remote 写法，只比较仓库路径。
func RepoMatches(configured, payload string) bool {
	a, b := normalizeRepo(configured), normalizeRepo(payload)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	// 配置可能带 github.com 前缀，payload 只有 owner/repo。
	ap, bp := repoParts(a), repoParts(b)
	if len(ap) >= 2 && len(bp) >= 2 {
		return strings.Join(ap[len(ap)-2:], "/") == strings.Join(bp[len(bp)-2:], "/")
	}
	return false
}

func normalizeRepo(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "git@")
	s = strings.Replace(s, ":", "/", 1)
	s = strings.TrimSuffix(s, ".git")
	s = strings.Trim(s, "/")
	return s
}

func repoParts(s string) []string {
	return strings.Split(strings.Trim(s, "/"), "/")
}

// MatchBranch 支持逗号分隔的精确分支名与通配 *。
func MatchBranch(filter, branch string) bool {
	if branch == "" {
		return false
	}
	if strings.TrimSpace(filter) == "" {
		return true
	}
	for _, f := range strings.Split(filter, ",") {
		f = strings.TrimSpace(f)
		if f == "*" {
			return true
		}
		if f == branch {
			return true
		}
	}
	return false
}

type githubPayload struct {
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	HeadCommit struct {
		ID string `json:"id"`
	} `json:"head_commit"`
}

type gitlabPayload struct {
	ObjectKind  string `json:"object_kind"`
	Ref         string `json:"ref"`
	After       string `json:"after"`
	CheckoutSHA string `json:"checkout_sha"`
	Project     struct {
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
}

// giteaPayload 的 push 负载与 GitHub 基本一致；Gitea 同时下发 GitHub 兼容头，
// 所以 Detect 必须先认 X-Gitea-*，签名仍以 X-Gitea-Signature 为准。
type giteaPayload struct {
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	HeadCommit struct {
		ID string `json:"id"`
	} `json:"head_commit"`
}
