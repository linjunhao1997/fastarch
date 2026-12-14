package runner

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const maxStageLogBytes = 200 << 10

type BuildSpec struct {
	Image      string
	ContextDir string
	// Dockerfile 是相对 ContextDir 的路径（默认 Dockerfile）。
	// 多服务单仓库时 ContextDir 固定为仓库根，Dockerfile 指到服务目录。
	Dockerfile string
	Version    string
	// ArgName 是单参数模式下的变量名（默认 APP_VERSION），保留兼容。
	ArgName string
	// BuildArgs 是显式构建参数表；非空时以它为准，不再拼 ArgName。
	// monorepo 模式下 cd 会填入 APP_VERSION/SERVICE/SERVICE_DIR/GIT_SHA 等。
	BuildArgs map[string]string
}

type DeploySpec struct {
	ContainerName string
	Image         string
	HostPort      int
	ContainerPort int
	Version       string
	// 以下字段仅 K8s 运行时使用；Docker 运行时忽略。
	Namespace   string
	IngressHost string
	HealthPath  string
	// ImagePullSecret 是拉取私有仓库镜像用的 Secret 名（同命名空间内）。
	ImagePullSecret string
	// Replicas/Env/ResourcesJSON/Labels 来自期望状态（t_workload_spec）：
	// 流水线发布也以登记为准，避免「控制台改过的副本数/配额」在下次发布被冲掉。
	Replicas      int
	Env           map[string]string
	ResourcesJSON string
	Labels        map[string]string
	// WorkloadOnly 只更新工作负载的镜像，不重建 Service/Ingress（K8s）。
	// monorepo 发布平台自有服务时用：Service 是多端口（http+grpc）、由 bootstrap 清单维护。
	WorkloadOnly bool
}

// PushSpec 是把构建产物推到镜像仓库的输入。
type PushSpec struct {
	// Image 是完整镜像引用，含仓库地址与 tag。
	Image    string
	Username string
	Password string
}

type VerifySpec struct {
	URL          string
	ExpectSubstr string
	Timeout      time.Duration
	// Host 非空时写入 Host 头，用于经统一入口按域名回源校验。
	Host string
}

// Runner 是平台执行交付动作的接口。生产实现调用 wslc，测试用 FakeRunner。
type Runner interface {
	Build(ctx context.Context, spec BuildSpec) (string, error)
	Deploy(ctx context.Context, spec DeploySpec) (string, error)
	Verify(ctx context.Context, spec VerifySpec) error
	StopContainer(ctx context.Context, name string) error
}

// Pusher 是可选能力：运行时支持把镜像推到远端仓库时实现。
// WSLCRunner 不实现（镜像只在本机 wslc 存储里），因此按能力断言而不是塞进 Runner。
type Pusher interface {
	Push(ctx context.Context, spec PushSpec) (string, error)
}

// RolloutWaiter 是「部署后等就绪」的可选能力，K8s 运行时实现。
// monorepo 发布用它替代 HTTP 健康检查：平台服务的 /healthz /ping 可能被
// 鉴权中间件拦（401）或没注册（404），看 Deployment 的可用副本更可靠。
type RolloutWaiter interface {
	WaitRollout(ctx context.Context, spec DeploySpec) error
}

// WSLCRunner 通过 wslc（Docker 兼容 CLI）在本机 WSL 容器运行时执行动作。
type WSLCRunner struct {
	CLI     string
	WorkDir string
	Timeout time.Duration
	HTTP    *http.Client
}

func NewWSLCRunner(cli, workDir string, timeout time.Duration) *WSLCRunner {
	return &WSLCRunner{
		CLI:     cli,
		WorkDir: workDir,
		Timeout: timeout,
		HTTP:    &http.Client{Timeout: 5 * time.Second},
	}
}

func (r *WSLCRunner) Build(ctx context.Context, spec BuildSpec) (string, error) {
	contextDir := spec.ContextDir
	if !filepath.IsAbs(contextDir) {
		contextDir = filepath.Join(r.WorkDir, contextDir)
	}
	if _, err := os.Stat(contextDir); err != nil {
		return "", fmt.Errorf("构建上下文不存在：%s", contextDir)
	}
	argName := spec.ArgName
	if argName == "" {
		argName = "APP_VERSION"
	}
	arg := fmt.Sprintf("--build-arg=%s=%s", argName, spec.Version)
	args := []string{"build", "-t", spec.Image, arg, contextDir}
	return r.run(ctx, "build", args)
}

func (r *WSLCRunner) Deploy(ctx context.Context, spec DeploySpec) (string, error) {
	var logs strings.Builder
	logs.WriteString(fmt.Sprintf("[deploy] 清理旧容器 %s\n", spec.ContainerName))
	// 旧容器不存在时 stop/remove 会失败，这属于正常清理，不影响部署。
	_, _ = r.run(ctx, "stop", []string{"stop", spec.ContainerName})
	_, _ = r.run(ctx, "remove", []string{"remove", spec.ContainerName})

	logs.WriteString(fmt.Sprintf("[deploy] 启动容器 %s（%s → 127.0.0.1:%d）\n", spec.ContainerName, spec.Image, spec.HostPort))
	args := []string{
		"run", "-d",
		"--name", spec.ContainerName,
		"-p", fmt.Sprintf("127.0.0.1:%d:%d", spec.HostPort, spec.ContainerPort),
		"-e", fmt.Sprintf("APP_VERSION=%s", spec.Version),
		spec.Image,
	}
	out, err := r.run(ctx, "run", args)
	logs.WriteString(out)
	if err != nil {
		return truncate(logs.String()), fmt.Errorf("启动容器失败：%w", err)
	}
	time.Sleep(1 * time.Second)
	return truncate(logs.String()), nil
}

func (r *WSLCRunner) Verify(ctx context.Context, spec VerifySpec) error {
	return verifyHTTP(ctx, r.HTTP, spec)
}

// verifyHTTP 轮询健康检查地址，直到 2xx 且命中期望子串，或超时。
// 两个运行时实现（wslc CLI 与 Docker Engine API）共用这段逻辑。
func verifyHTTP(ctx context.Context, client *http.Client, spec VerifySpec) error {
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for attempt := 1; time.Now().Before(deadline); attempt++ {
		select {
		case <-ctx.Done():
			return fmt.Errorf("健康检查被取消：%w", ctx.Err())
		default:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
		if err != nil {
			return fmt.Errorf("构造健康检查请求失败：%w", err)
		}
		if spec.Host != "" {
			req.Host = spec.Host
		}
		resp, err := client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				if spec.ExpectSubstr == "" || bytes.Contains(body, []byte(spec.ExpectSubstr)) {
					return nil
				}
				lastErr = fmt.Errorf("健康检查内容不符：期望包含 %q，实际 %q", spec.ExpectSubstr, truncate(string(body)))
			} else {
				lastErr = fmt.Errorf("健康检查未通过：GET %s 返回 %d", spec.URL, resp.StatusCode)
			}
		} else {
			lastErr = fmt.Errorf("健康检查连接失败：GET %s：%v", spec.URL, err)
		}
		time.Sleep(1 * time.Second)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("健康检查超时：GET %s", spec.URL)
	}
	return lastErr
}

func (r *WSLCRunner) StopContainer(ctx context.Context, name string) error {
	_, err := r.run(ctx, "stop", []string{"stop", name})
	return err
}

func (r *WSLCRunner) run(ctx context.Context, label string, args []string) (string, error) {
	tctx := ctx
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		tctx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(tctx, r.CLI, args...)
	cmd.Dir = r.WorkDir
	out, err := cmd.CombinedOutput()
	logs := truncate(fmt.Sprintf("[%s] $ %s %s\n%s", label, r.CLI, strings.Join(args, " "), string(out)))
	if err != nil {
		if tctx.Err() == context.DeadlineExceeded {
			return logs, fmt.Errorf("命令超时（%s）：%s", r.Timeout, r.CLI+" "+strings.Join(args, " "))
		}
		return logs, fmt.Errorf("命令失败（%s %s）：%w", r.CLI, strings.Join(args, " "), err)
	}
	return logs, nil
}

func truncate(s string) string {
	if len(s) <= maxStageLogBytes {
		return s
	}
	return s[:maxStageLogBytes] + "\n...[日志超过 200KB，已截断]"
}
