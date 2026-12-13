package source

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// ErrInvalidRepoURL 表示仓库地址不是受支持的 Git URL。
	ErrInvalidRepoURL = errors.New("仓库地址不合法")
	scpLikePattern    = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+:[^\s]+$`)
	bareHostPattern   = regexp.MustCompile(`^[A-Za-z0-9.-]+/[^\s]+$`)
	refPattern        = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
	commitPattern     = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

// Spec 描述一次源码获取：仓库、引用（分支/标签）与可选精确提交。
type Spec struct {
	RepoURL   string
	Ref       string
	CommitSHA string
	Pipeline  string
	RunID     int64
}

// Result 返回 checkout 目录、实际 HEAD 与 git 过程日志。
type Result struct {
	Dir       string
	CommitSHA string
	Log       string
}

// Fetcher 是源码获取端口，release 只依赖这个接口，测试可替换。
type Fetcher interface {
	Fetch(ctx context.Context, spec Spec) (Result, error)
	Cleanup(dir string) error
}

// GitFetcher 用系统 git 做浅克隆，支持 HTTPS Token 与 SSH agent。
type GitFetcher struct {
	workDir   string
	gitBin    string
	depth     int
	token     string
	cloneBase string
}

func NewGitFetcher(workDir, gitBin string, depth int, token, cloneBase string) *GitFetcher {
	if gitBin == "" {
		gitBin = "git"
	}
	if depth <= 0 {
		depth = 1
	}
	if token == "" {
		token = os.Getenv("CD_GIT_TOKEN")
	}
	if cloneBase == "" {
		cloneBase = os.Getenv("CD_GIT_CLONE_BASE")
	}
	return &GitFetcher{workDir: workDir, gitBin: gitBin, depth: depth, token: token, cloneBase: cloneBase}
}

// RewriteCloneBase 对外暴露同一套改写规则：仓库列表给前端的地址也要是可用的。
func RewriteCloneBase(repoURL, cloneBase string) string {
	return rewriteLoopback(repoURL, cloneBase)
}

// rewriteLoopback 把 127.0.0.1 / localhost / 0.0.0.0 形式的仓库地址替换成
// cloneBase 的 scheme+host。自建 Git 控制台地址常写成 127.0.0.1，浏览器能开、
// 集群里的 cd-service 却打不通；配置 cloneBase 后两边都拿到可用地址。
// cloneBase 为空、地址无 scheme 或不是回环地址时原样返回。
func rewriteLoopback(repoURL, cloneBase string) string {
	base := strings.TrimSpace(cloneBase)
	if base == "" {
		return repoURL
	}
	baseURL, err := url.Parse(base)
	if err != nil || baseURL.Host == "" {
		return repoURL
	}
	parsed, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return repoURL
	}
	host := parsed.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "0.0.0.0" && host != "::1" {
		return repoURL
	}
	parsed.Scheme = baseURL.Scheme
	parsed.Host = baseURL.Host
	return parsed.String()
}

func (f *GitFetcher) Fetch(ctx context.Context, spec Spec) (Result, error) {
	repo, err := NormalizeRepoURL(rewriteLoopback(spec.RepoURL, f.cloneBase))
	if err != nil {
		return Result{}, err
	}
	ref := strings.TrimSpace(spec.Ref)
	if ref != "" && !refPattern.MatchString(ref) || strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") {
		return Result{}, fmt.Errorf("Git 引用不合法：%q", spec.Ref)
	}
	sha := strings.TrimSpace(spec.CommitSHA)
	if sha != "" && !commitPattern.MatchString(sha) {
		return Result{}, fmt.Errorf("commit SHA 不合法：%q", spec.CommitSHA)
	}
	dest := filepath.Join(f.workDir, "builds", fmt.Sprintf("%s-%d", spec.Pipeline, spec.RunID))
	if err := os.RemoveAll(dest); err != nil {
		return Result{}, fmt.Errorf("清理旧 checkout 失败：%w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return Result{}, fmt.Errorf("创建 builds 目录失败：%w", err)
	}

	args := []string{"clone", "--depth", fmt.Sprintf("%d", f.depth), "--single-branch"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, "--", repoWithToken(repo, f.token), dest)
	logText, err := f.run(ctx, repo, args...)
	if err != nil {
		_ = os.RemoveAll(dest)
		return Result{Log: logText}, fmt.Errorf("git clone 失败：%w", err)
	}

	if sha != "" {
		checkoutLog, cerr := f.runIn(ctx, repo, dest, "checkout", "--detach", sha)
		logText += checkoutLog
		if cerr != nil {
			// 浅克隆可能不包含目标提交，补一次 fetch 再试。
			fetchLog, ferr := f.runIn(ctx, repo, dest, "fetch", "--depth", fmt.Sprintf("%d", f.depth), "origin", sha)
			logText += fetchLog
			if ferr != nil {
				_ = os.RemoveAll(dest)
				return Result{Log: logText}, fmt.Errorf("checkout %s 失败：%w", sha, ferr)
			}
			checkoutLog, cerr = f.runIn(ctx, repo, dest, "checkout", "--detach", sha)
			logText += checkoutLog
			if cerr != nil {
				_ = os.RemoveAll(dest)
				return Result{Log: logText}, fmt.Errorf("checkout %s 失败：%w", sha, cerr)
			}
		}
	}

	head, err := f.outputIn(ctx, repo, dest, "rev-parse", "HEAD")
	if err != nil {
		_ = os.RemoveAll(dest)
		return Result{Log: logText}, fmt.Errorf("读取 HEAD 失败：%w", err)
	}
	head = strings.TrimSpace(head)
	if sha != "" && !strings.HasPrefix(strings.ToLower(head), strings.ToLower(sha)) {
		_ = os.RemoveAll(dest)
		return Result{Log: logText}, fmt.Errorf("HEAD=%s 与期望提交 %s 不一致", head, sha)
	}
	logText += fmt.Sprintf("[source] %s ref=%s commit=%s\n", redactURL(repo), refOrHead(ref), head)
	if f.token != "" {
		logText = strings.ReplaceAll(logText, f.token, "***")
		logText = strings.ReplaceAll(logText, url.QueryEscape(f.token), "***")
	}
	return Result{Dir: dest, CommitSHA: head, Log: logText}, nil
}

func (f *GitFetcher) Cleanup(dir string) error {
	if dir == "" {
		return nil
	}
	return os.RemoveAll(dir)
}

func (f *GitFetcher) run(ctx context.Context, repo string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, f.gitBin, args...)
	cmd.Dir = f.workDir
	cmd.Env = gitEnv(repo)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (f *GitFetcher) runIn(ctx context.Context, repo, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, f.gitBin, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(repo)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (f *GitFetcher) outputIn(ctx context.Context, repo, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, f.gitBin, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(repo)
	out, err := cmd.Output()
	return string(out), err
}

// gitEnv 在继承的进程环境上禁止交互提示，并把仓库主机加入 NO_PROXY。
// 本机 Gitea 常是 127.0.0.1:3000，开发机常配 http_proxy（如 127.0.0.1:7890），
// 不绕过就会 clone 失败：Failed to connect to 127.0.0.1 port 7890。
func gitEnv(repo string) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	host := repoHost(repo)
	if host == "" {
		return env
	}
	skip := mergeHosts(os.Getenv("NO_PROXY"), os.Getenv("no_proxy"), host, "127.0.0.1", "localhost", "::1")
	return append(env, "NO_PROXY="+skip, "no_proxy="+skip)
}

func repoHost(repo string) string {
	if u, err := url.Parse(repo); err == nil && u.Host != "" {
		return u.Hostname()
	}
	// git@host:path 形式
	if i := strings.Index(repo, "@"); i >= 0 {
		rest := repo[i+1:]
		if j := strings.IndexAny(rest, ":/"); j > 0 {
			return rest[:j]
		}
	}
	return ""
}

func mergeHosts(existing ...string) string {
	seen := map[string]bool{}
	var out []string
	for _, chunk := range existing {
		for _, h := range strings.Split(chunk, ",") {
			h = strings.TrimSpace(h)
			if h == "" || seen[h] {
				continue
			}
			seen[h] = true
			out = append(out, h)
		}
	}
	return strings.Join(out, ",")
}

// NormalizeRepoURL 接受 https/ssh/git 等 URL、git@host:path 与裸域名路径。
func NormalizeRepoURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrInvalidRepoURL
	}
	if strings.ContainsAny(raw, " \t\r\n") || strings.HasPrefix(raw, "-") {
		return "", ErrInvalidRepoURL
	}
	if scpLikePattern.MatchString(raw) {
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err == nil && u.Scheme != "" {
		switch u.Scheme {
		case "https", "http", "ssh", "git":
			if u.Host == "" {
				return "", ErrInvalidRepoURL
			}
			return raw, nil
		case "file":
			// Fetcher 支持 file:// 以便本地测试；流水线配置层会拒绝它。
			return raw, nil
		default:
			return "", ErrInvalidRepoURL
		}
	}
	if strings.Contains(raw, "://") {
		return "", ErrInvalidRepoURL
	}
	if !bareHostPattern.MatchString(raw) {
		return "", ErrInvalidRepoURL
	}
	return "https://" + raw, nil
}

func repoWithToken(repo, token string) string {
	if token == "" {
		return repo
	}
	u, err := url.Parse(repo)
	if err != nil || u.Host == "" {
		return repo
	}
	// 自建 Gitea 常走 http://127.0.0.1:3000，这里同时支持 http 与 https；
	// ssh 地址交给 SSH agent/key，不做改写。
	switch u.Scheme {
	case "https", "http":
	default:
		return repo
	}
	u.User = url.UserPassword("x-access-token", token)
	return u.String()
}

func redactURL(repo string) string {
	u, err := url.Parse(repo)
	if err != nil || u.User == nil {
		return repo
	}
	u.User = nil
	return u.String()
}

func refOrHead(ref string) string {
	if ref == "" {
		return "default"
	}
	return ref
}
