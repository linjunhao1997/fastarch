package runner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cd-service/pkg/runtime/docker"
)

// DockerRunner 通过 Docker Engine HTTP API 在本机 dockerd 上构建镜像、起容器。
//
// 与 WSLCRunner 的区别：镜像落在 Docker Engine 自己的镜像库里（`docker images`
// 可见、可 push、可被管控面的镜像列表读到），而不是 wslc 私有的存储。
type DockerRunner struct {
	Client  *docker.Client
	WorkDir string
	Timeout time.Duration
	Labels  map[string]string
	HTTP    *http.Client
}

// NewDockerRunner 构造 Docker Engine 运行时。
func NewDockerRunner(client *docker.Client, workDir string, timeout time.Duration) *DockerRunner {
	return &DockerRunner{
		Client:  client,
		WorkDir: workDir,
		Timeout: timeout,
		Labels:  map[string]string{"managed-by": "fastarch-cd"},
		HTTP:    &http.Client{Timeout: 5 * time.Second},
	}
}

func (r *DockerRunner) Build(ctx context.Context, spec BuildSpec) (string, error) {
	contextDir := spec.ContextDir
	if !filepath.IsAbs(contextDir) {
		contextDir = filepath.Join(r.WorkDir, contextDir)
	}
	if _, err := os.Stat(contextDir); err != nil {
		return "", fmt.Errorf("构建上下文不存在：%s", contextDir)
	}
	args := spec.BuildArgs
	if len(args) == 0 {
		argName := spec.ArgName
		if argName == "" {
			argName = "APP_VERSION"
		}
		args = map[string]string{argName: spec.Version}
	}
	tctx, cancel := r.withTimeout(ctx)
	defer cancel()

	var logs strings.Builder
	emit := func(line string) {
		logs.WriteString(line)
		logs.WriteString("\n")
	}
	argKeys := make([]string, 0, len(args))
	for k := range args {
		argKeys = append(argKeys, k)
	}
	sort.Strings(argKeys)
	var argText strings.Builder
	for _, k := range argKeys {
		argText.WriteString(fmt.Sprintf(" --build-arg=%s=%s", k, args[k]))
	}
	emit(fmt.Sprintf("[build] docker build -f %s -t %s%s %s",
		dockerfileName(spec.Dockerfile), spec.Image, argText.String(), contextDir))
	image, err := r.Client.Build(tctx, docker.BuildOptions{
		ContextDir: contextDir,
		Image:      spec.Image,
		Version:    spec.Version,
		Dockerfile: spec.Dockerfile,
		BuildArgs:  args,
	}, emit)
	if err != nil {
		return truncate(logs.String()), r.wrapErr("构建镜像失败", tctx, err)
	}
	emit(fmt.Sprintf("[build] 镜像已写入 Docker：%s:%s（id %s）", spec.Image, spec.Version, image))
	return truncate(logs.String()), nil
}

// dockerfileName 只用于日志展示，真正落给引擎的是 spec.Dockerfile 原值。
func dockerfileName(name string) string {
	if name == "" {
		return "Dockerfile"
	}
	return name
}

// Push 把镜像推到远端仓库（Harbor 等）。认证走 Engine 的 X-Registry-Auth，
// 不依赖容器内的 docker login 状态。
func (r *DockerRunner) Push(ctx context.Context, spec PushSpec) (string, error) {
	tctx, cancel := r.withTimeout(ctx)
	defer cancel()

	var logs strings.Builder
	emit := func(line string) {
		logs.WriteString(line)
		logs.WriteString("\n")
	}
	emit(fmt.Sprintf("[push] docker push %s", spec.Image))
	if err := r.Client.Push(tctx, docker.PushOptions{
		Image:    spec.Image,
		Username: spec.Username,
		Password: spec.Password,
	}, emit); err != nil {
		return truncate(logs.String()), r.wrapErr("推送镜像失败", tctx, err)
	}
	emit(fmt.Sprintf("[push] 已推送到仓库：%s", spec.Image))
	return truncate(logs.String()), nil
}

func (r *DockerRunner) Deploy(ctx context.Context, spec DeploySpec) (string, error) {
	tctx, cancel := r.withTimeout(ctx)
	defer cancel()

	var logs strings.Builder
	emit := func(format string, args ...any) {
		logs.WriteString(fmt.Sprintf(format, args...))
		logs.WriteString("\n")
	}
	emit("[deploy] 清理旧容器 %s", spec.ContainerName)
	// 旧容器不存在时删除会 404，属于正常清理。
	if err := r.Client.RemoveContainer(tctx, spec.ContainerName, true); err != nil && !errors.Is(err, docker.ErrNotFound) {
		emit("[deploy] 清理旧容器失败（忽略）：%v", err)
	}

	emit("[deploy] 创建容器 %s（%s → 127.0.0.1:%d）", spec.ContainerName, spec.Image, spec.HostPort)
	id, err := r.Client.CreateContainer(tctx, docker.CreateSpec{
		Name:          spec.ContainerName,
		Image:         spec.Image,
		Env:           []string{fmt.Sprintf("APP_VERSION=%s", spec.Version)},
		HostIP:        "127.0.0.1",
		HostPort:      spec.HostPort,
		ContainerPort: spec.ContainerPort,
		Labels:        r.Labels,
	})
	if err != nil {
		return truncate(logs.String()), r.wrapErr("创建容器失败", tctx, err)
	}
	if err := r.Client.StartContainer(tctx, id); err != nil {
		return truncate(logs.String()), r.wrapErr("启动容器失败", tctx, err)
	}
	emit("[deploy] 已启动 %s（%s）", spec.ContainerName, id)
	time.Sleep(1 * time.Second)
	return truncate(logs.String()), nil
}

func (r *DockerRunner) Verify(ctx context.Context, spec VerifySpec) error {
	return verifyHTTP(ctx, r.HTTP, spec)
}

func (r *DockerRunner) StopContainer(ctx context.Context, name string) error {
	tctx, cancel := r.withTimeout(ctx)
	defer cancel()
	_ = r.Client.Action(tctx, name, "stop", nil)
	if err := r.Client.RemoveContainer(tctx, name, true); err != nil && !errors.Is(err, docker.ErrNotFound) {
		return err
	}
	return nil
}

func (r *DockerRunner) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.Timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, r.Timeout)
}

func (r *DockerRunner) wrapErr(prefix string, ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s：超时（%s）", prefix, r.Timeout)
	}
	return fmt.Errorf("%s：%w", prefix, err)
}
