package gitprovider

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"cd-service/pkg/source"
)

// GitLister 通过 `git ls-remote` 查询已知仓库的分支，不枚举仓库。
type GitLister struct {
	gitBin string
	token  string
}

func NewGitLister(gitBin, token string, _ time.Duration) *GitLister {
	if gitBin == "" {
		gitBin = "git"
	}
	if token == "" {
		token = os.Getenv("CD_GIT_TOKEN")
	}
	return &GitLister{gitBin: gitBin, token: token}
}

func (l *GitLister) ListBranches(ctx context.Context, repository, query string, limit int) ([]Branch, string, error) {
	repo, err := source.NormalizeRepoURL(repository)
	if err != nil || strings.HasPrefix(strings.ToLower(repo), "file:") {
		return nil, "", fmt.Errorf("仓库地址不合法：%s", repository)
	}
	cmd := exec.CommandContext(ctx, l.gitBin, "ls-remote", "--symref", repoWithToken(repo, l.token))
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	logText := string(out)
	if l.token != "" {
		logText = strings.ReplaceAll(logText, l.token, "***")
		logText = strings.ReplaceAll(logText, url.QueryEscape(l.token), "***")
	}
	if err != nil {
		msg := strings.TrimSpace(logText)
		if msg == "" {
			msg = err.Error()
		}
		return nil, "", fmt.Errorf("git ls-remote 失败：%s", msg)
	}
	items, def := parseLSRemote(logText, query, clampLimit(limit, defaultBranchLimit))
	return items, def, nil
}

func parseLSRemote(raw, query string, limit int) ([]Branch, string) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	defaultBranch := ""
	items := make([]Branch, 0, limit)
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ref: ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && strings.HasPrefix(fields[1], "refs/heads/") {
				defaultBranch = strings.TrimPrefix(fields[1], "refs/heads/")
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(fields[1], "refs/heads/") {
			continue
		}
		name := strings.TrimPrefix(fields[1], "refs/heads/")
		if name == "" {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(query)) {
			continue
		}
		items = append(items, Branch{
			Name:      name,
			CommitSHA: fields[0],
			IsDefault: name == defaultBranch,
		})
		if len(items) >= limit {
			break
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].IsDefault != items[j].IsDefault {
			return items[i].IsDefault
		}
		return items[i].Name < items[j].Name
	})
	return items, defaultBranch
}

func repoWithToken(repo, token string) string {
	if token == "" || !strings.HasPrefix(repo, "https://") {
		return repo
	}
	u, err := url.Parse(repo)
	if err != nil || u.Host == "" {
		return repo
	}
	u.User = url.UserPassword("x-access-token", token)
	return u.String()
}
