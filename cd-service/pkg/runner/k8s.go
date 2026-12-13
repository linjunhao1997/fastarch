package runner

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"cd-service/pkg/runtime/k8s"
)

// K8sRunner 把发布落到 Kubernetes：构建仍在 Docker Engine 完成；镜像有两种进节点方式：
//  1. 配了镜像仓库（UseRegistry=true）：push 到仓库，节点按 Deployment 里的引用自己拉；
//  2. 没配仓库（开发兜底）：docker save | ctr import 灌进 kind 节点（KindNode 非空时）。
type K8sRunner struct {
	Docker      *DockerRunner
	Kube        *k8s.Client
	WorkDir     string
	Timeout     time.Duration
	KindNode    string
	WSLDistro   string
	IngressPort int
	// UseRegistry 为 true 时不再往节点灌镜像，改由节点从仓库拉。
	UseRegistry bool
	HTTP        *http.Client
}

// NewK8sRunner 构造 Kubernetes 运行时。构建复用 DockerRunner，保证镜像落在 Docker 库。
func NewK8sRunner(build *DockerRunner, kube *k8s.Client, workDir string, timeout time.Duration) *K8sRunner {
	return &K8sRunner{
		Docker:  build,
		Kube:    kube,
		WorkDir: workDir,
		Timeout: timeout,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Build 与 Docker 运行时一致：镜像构建进 Docker 镜像库。
func (r *K8sRunner) Build(ctx context.Context, spec BuildSpec) (string, error) {
	return r.Docker.Build(ctx, spec)
}

// Push 与 Docker 运行时一致：由 Engine 推送到远端仓库。
func (r *K8sRunner) Push(ctx context.Context, spec PushSpec) (string, error) {
	return r.Docker.Push(ctx, spec)
}

// Deploy 先把镜像送到节点（仓库拉取，或灌进 kind 节点），再 apply 工作负载/服务/入口。
func (r *K8sRunner) Deploy(ctx context.Context, spec DeploySpec) (string, error) {
	tctx, cancel := r.withTimeout(ctx)
	defer cancel()

	var logs strings.Builder
	emit := func(format string, args ...any) {
		logs.WriteString(fmt.Sprintf(format, args...))
		logs.WriteString("\n")
	}

	if r.KindNode != "" && !r.UseRegistry {
		emit("[deploy] 导入镜像到节点 %s", r.KindNode)
		if err := r.loadImage(tctx, spec.Image); err != nil {
			return truncate(logs.String()), err
		}
	}

	emit("[deploy] apply %s/%s ← %s", spec.Namespace, spec.ContainerName, spec.Image)
	if err := r.Kube.DeployApp(tctx, k8s.AppSpec{
		Namespace:       spec.Namespace,
		Name:            spec.ContainerName,
		Image:           spec.Image,
		Version:         spec.Version,
		ContainerPort:   spec.ContainerPort,
		HealthPath:      spec.HealthPath,
		IngressHost:     spec.IngressHost,
		ImagePullSecret: spec.ImagePullSecret,
		Replicas:        spec.Replicas,
		Env:             spec.Env,
		ResourcesJSON:   spec.ResourcesJSON,
		ExtraLabels:     spec.Labels,
	}); err != nil {
		return truncate(logs.String()), fmt.Errorf("发布到 Kubernetes 失败：%w", err)
	}
	if spec.IngressHost != "" {
		emit("[deploy] 入口 http://%s:%d/", spec.IngressHost, r.IngressPort)
	}
	emit("[deploy] 工作负载已提交：%s（命名空间 %s）", spec.ContainerName, spec.Namespace)
	time.Sleep(time.Second)
	return truncate(logs.String()), nil
}

func (r *K8sRunner) Verify(ctx context.Context, spec VerifySpec) error {
	return verifyHTTP(ctx, r.HTTP, spec)
}

// Diagnose 在健康检查失败后补充 Pod 侧原因（镜像拉取失败、容器起不来等）。
// 只读查询，失败不影响主流程。
func (r *K8sRunner) Diagnose(ctx context.Context, namespace, name string) (string, error) {
	if r.Kube == nil || namespace == "" || name == "" {
		return "", nil
	}
	detail := r.Kube.PodIssues(ctx, namespace, name)
	return detail, nil
}

// StopContainer 删除应用对象（Deployment/Service/Ingress）。
// 发布链路不回滚到这一步：回滚走 Deploy + 上一版镜像，这里是显式下线用的。
func (r *K8sRunner) StopContainer(ctx context.Context, name string) error {
	namespace := ""
	if i := strings.LastIndex(name, ":"); i > 0 {
		namespace, name = name[:i], name[i+1:]
	}
	if namespace == "" {
		return fmt.Errorf("k8s 下线需要 <命名空间>:<应用名>，收到 %q", name)
	}
	tctx, cancel := r.withTimeout(ctx)
	defer cancel()
	return r.Kube.DeleteApp(tctx, namespace, name)
}

// loadImage 把本地 Docker 里的镜像灌进 kind 节点。
// kind load docker-image 在多架构清单上会报 content digest not found，
// 这里直接 docker save | ctr images import，语义相同且稳定。
//
// 服务跑在 Windows 宿主上时经 wsl 进 WSL 执行；服务跑在集群里（Pod 内）时
// WSLDistro 为空，直接在容器里执行，docker 走挂进来的宿主 dockerd socket。
func (r *K8sRunner) loadImage(ctx context.Context, image string) error {
	script := fmt.Sprintf("docker save %s | docker exec -i %s ctr -n k8s.io images import -", shellQuote(image), shellQuote(r.KindNode))
	var cmd *exec.Cmd
	if r.WSLDistro != "" {
		cmd = exec.CommandContext(ctx, "wsl", "-d", r.WSLDistro, "-e", "sh", "-lc", script)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-lc", script)
	}
	cmd.Dir = r.WorkDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("导入镜像到节点失败：%w：%s", err, truncate(string(out)))
	}
	return nil
}

func (r *K8sRunner) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.Timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, r.Timeout)
}

// shellQuote 只允许镜像/节点名这类安全字符，其余一律拒绝，避免拼进 shell。
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '/' || c == ':' || c == '_' || c == '-' || c == '@' {
			continue
		}
		return "''"
	}
	return s
}

// resolveContext 仅用于把相对构建上下文转成绝对路径（与 DockerRunner 保持一致）。
func (r *K8sRunner) resolveContext(dir string) string {
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(r.WorkDir, dir)
}
