// Package k8s 是 Kubernetes 管控面的原生 client-go 适配层。
//
// 集群来自服务端配置（每个集群一份 kubeconfig），按「集群 → 命名空间 → 工作负载 →
// Pod」四层提供查询与操作；不暴露 kubeconfig 内容，只回传名称与 API Server 地址。
package k8s

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/util/exec"
)

// ClusterConfig 是一个集群的接入配置。
type ClusterConfig struct {
	Name       string
	Kubeconfig string
	Context    string
	Default    bool
}

// ErrUnknownCluster 表示集群名不在配置清单内。
var ErrUnknownCluster = fmt.Errorf("k8s: unknown cluster")

// Registry 按集群名持有 client-go 客户端，懒加载并缓存。
type Registry struct {
	cfgs  []ClusterConfig
	mu    sync.Mutex
	cache map[string]*Client
}

// NewRegistry 构造集群注册表。
func NewRegistry(cfgs []ClusterConfig) *Registry {
	return &Registry{cfgs: cfgs, cache: map[string]*Client{}}
}

// Configs 返回全部集群配置（不含 kubeconfig 内容）。
func (r *Registry) Configs() []ClusterConfig { return r.cfgs }

// DefaultName 返回默认集群名；没有显式 default 时取第一个。
func (r *Registry) DefaultName() string {
	for _, c := range r.cfgs {
		if c.Default {
			return c.Name
		}
	}
	if len(r.cfgs) > 0 {
		return r.cfgs[0].Name
	}
	return ""
}

// Client 按集群名取客户端，首次调用时建立连接配置。
func (r *Registry) Client(name string) (*Client, error) {
	c, err := r.configFor(name)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if client, ok := r.cache[c.Name]; ok {
		return client, nil
	}
	client, err := newClient(c)
	if err != nil {
		return nil, err
	}
	r.cache[c.Name] = client
	return client, nil
}

func (r *Registry) configFor(name string) (ClusterConfig, error) {
	if name == "" {
		name = r.DefaultName()
	}
	for _, c := range r.cfgs {
		if c.Name == name {
			return c, nil
		}
	}
	return ClusterConfig{}, fmt.Errorf("%w: %s", ErrUnknownCluster, name)
}

// Client 是单个集群的客户端。
type Client struct {
	Name string
	cfg  *rest.Config
	cs   kubernetes.Interface
}

func newClient(c ClusterConfig) (*Client, error) {
	restCfg, err := restConfigForCluster(c)
	if err != nil {
		return nil, err
	}
	restCfg.Timeout = 15 * time.Second
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf("init clientset for %s: %w", c.Name, err)
	}
	return &Client{Name: c.Name, cfg: restCfg, cs: cs}, nil
}

// restConfigForCluster 优先用配置里的 kubeconfig；kubeconfig 为空时回落集群内身份
// （ServiceAccount + kubernetes.default.svc），这样服务自己跑在集群里也不用挂证书。
func restConfigForCluster(c ClusterConfig) (*rest.Config, error) {
	if strings.TrimSpace(c.Kubeconfig) == "" {
		restCfg, err := rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("in-cluster config for %s（kubeconfig 为空且不在集群内）: %w", c.Name, err)
		}
		return restCfg, nil
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = c.Kubeconfig
	overrides := &clientcmd.ConfigOverrides{}
	if c.Context != "" {
		overrides.CurrentContext = c.Context
	}
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
	restCfg, err := cc.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig for %s: %w", c.Name, err)
	}
	return restCfg, nil
}

// ServerAddress 返回 API Server 地址（用于展示，不含凭据）。
func (c *Client) ServerAddress() string { return c.cfg.Host }

// Version 返回 API Server 版本，失败说明集群不可达。
func (c *Client) Version(ctx context.Context) (string, error) {
	info, err := c.cs.Discovery().ServerVersion()
	if err != nil {
		return "", err
	}
	return info.GitVersion, nil
}

// Counts 是集群资源计数（概览页用，一次拉全量后本地汇总）。
type Counts struct {
	Nodes       int32
	Namespaces  int32
	Workloads   int32
	Pods        int32
	PodsRunning int32
}

// Counts 汇总节点/命名空间/工作负载/Pod 数量。
func (c *Client) Counts(ctx context.Context) (*Counts, error) {
	out := &Counts{}
	nodes, err := c.cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out.Nodes = int32(len(nodes.Items))
	ns, err := c.cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out.Namespaces = int32(len(ns.Items))
	deps, err := c.cs.AppsV1().Deployments("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	sets, err := c.cs.AppsV1().StatefulSets("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	daemons, err := c.cs.AppsV1().DaemonSets("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out.Workloads = int32(len(deps.Items) + len(sets.Items) + len(daemons.Items))
	pods, err := c.cs.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out.Pods = int32(len(pods.Items))
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning {
			out.PodsRunning++
		}
	}
	return out, nil
}

// Namespace 是命名空间摘要。
type Namespace struct {
	Name    string
	Status  string
	Created time.Time
}

// ListNamespaces 返回命名空间列表。
func (c *Client) ListNamespaces(ctx context.Context) ([]Namespace, error) {
	list, err := c.cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]Namespace, 0, len(list.Items))
	for _, item := range list.Items {
		out = append(out, Namespace{
			Name:    item.Name,
			Status:  string(item.Status.Phase),
			Created: item.CreationTimestamp.Time,
		})
	}
	return out, nil
}

// Node 是节点摘要。
type Node struct {
	Name             string
	Status           string
	Roles            []string
	Version          string
	InternalIP       string
	OSImage          string
	ContainerRuntime string
	Created          time.Time
	Schedulable      bool
}

// ListNodes 返回节点列表。
func (c *Client) ListNodes(ctx context.Context) ([]Node, error) {
	list, err := c.cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(list.Items))
	for _, item := range list.Items {
		status := "NotReady"
		for _, cond := range item.Status.Conditions {
			if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
				status = "Ready"
			}
		}
		roles := make([]string, 0, 3)
		for label := range item.Labels {
			switch label {
			case "node-role.kubernetes.io/control-plane":
				roles = append(roles, "control-plane")
			case "node-role.kubernetes.io/master":
				roles = append(roles, "master")
			case "node-role.kubernetes.io/worker":
				roles = append(roles, "worker")
			}
		}
		out = append(out, Node{
			Name:             item.Name,
			Status:           status,
			Roles:            roles,
			Version:          item.Status.NodeInfo.KubeletVersion,
			InternalIP:       internalIP(item.Status.Addresses),
			OSImage:          item.Status.NodeInfo.OSImage,
			ContainerRuntime: item.Status.NodeInfo.ContainerRuntimeVersion,
			Created:          item.CreationTimestamp.Time,
			Schedulable:      !item.Spec.Unschedulable,
		})
	}
	return out, nil
}

func internalIP(addrs []corev1.NodeAddress) string {
	for _, a := range addrs {
		if a.Type == corev1.NodeInternalIP {
			return a.Address
		}
	}
	if len(addrs) > 0 {
		return addrs[0].Address
	}
	return ""
}

// Workload 是 deployment/statefulset/daemonset 的统一摘要。
type Workload struct {
	Cluster           string
	Namespace         string
	Kind              string
	Name              string
	DesiredReplicas   int32
	ReadyReplicas     int32
	AvailableReplicas int32
	Images            []string
	Created           time.Time
	Labels            map[string]string
}

// ListWorkloads 返回某命名空间下的工作负载；kind 为空表示三种类型都查。
func (c *Client) ListWorkloads(ctx context.Context, namespace, kind string) ([]Workload, error) {
	var out []Workload
	want := strings.ToLower(strings.TrimSpace(kind))
	appendDeployment := func(items []appsv1.Deployment) {
		for _, d := range items {
			out = append(out, Workload{
				Cluster: c.Name, Namespace: d.Namespace, Kind: "deployment", Name: d.Name,
				DesiredReplicas:   replicasOf(d.Spec.Replicas),
				ReadyReplicas:     d.Status.ReadyReplicas,
				AvailableReplicas: d.Status.AvailableReplicas,
				Images:            deploymentImages(d.Spec.Template.Spec.Containers),
				Created:           d.CreationTimestamp.Time,
				Labels:            d.Labels,
			})
		}
	}
	appendStatefulSet := func(items []appsv1.StatefulSet) {
		for _, s := range items {
			out = append(out, Workload{
				Cluster: c.Name, Namespace: s.Namespace, Kind: "statefulset", Name: s.Name,
				DesiredReplicas:   replicasOf(s.Spec.Replicas),
				ReadyReplicas:     s.Status.ReadyReplicas,
				AvailableReplicas: s.Status.AvailableReplicas,
				Images:            deploymentImages(s.Spec.Template.Spec.Containers),
				Created:           s.CreationTimestamp.Time,
				Labels:            s.Labels,
			})
		}
	}
	appendDaemonSet := func(items []appsv1.DaemonSet) {
		for _, d := range items {
			out = append(out, Workload{
				Cluster: c.Name, Namespace: d.Namespace, Kind: "daemonset", Name: d.Name,
				DesiredReplicas:   d.Status.DesiredNumberScheduled,
				ReadyReplicas:     d.Status.NumberReady,
				AvailableReplicas: d.Status.NumberAvailable,
				Images:            deploymentImages(d.Spec.Template.Spec.Containers),
				Created:           d.CreationTimestamp.Time,
				Labels:            d.Labels,
			})
		}
	}

	if want == "" || want == "deployment" {
		list, err := c.cs.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		appendDeployment(list.Items)
	}
	if want == "" || want == "statefulset" {
		list, err := c.cs.AppsV1().StatefulSets(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		appendStatefulSet(list.Items)
	}
	if want == "" || want == "daemonset" {
		list, err := c.cs.AppsV1().DaemonSets(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		appendDaemonSet(list.Items)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func replicasOf(v *int32) int32 {
	if v == nil {
		return 1
	}
	return *v
}

func deploymentImages(containers []corev1.Container) []string {
	images := make([]string, 0, len(containers))
	for _, ct := range containers {
		if ct.Image != "" {
			images = append(images, ct.Image)
		}
	}
	return images
}

// CreateDeploymentRequest 是创建工作负载的输入。
type CreateDeploymentRequest struct {
	Namespace     string
	Name          string
	Image         string
	Replicas      int32
	ContainerPort int32
	Labels        map[string]string
	Env           map[string]string
}

// CreateDeployment 创建一个单容器 Deployment，并打上 app=<name> 标签。
func (c *Client) CreateDeployment(ctx context.Context, req CreateDeploymentRequest) (*Workload, error) {
	replicas := req.Replicas
	if replicas <= 0 {
		replicas = 1
	}
	// 选择器固定用 app=<name>：用户标签只补充模板标签，不允许覆盖选择器键（Deployment 选择器不可变）。
	labels := map[string]string{"app": req.Name}
	for k, v := range req.Labels {
		if k == "app" {
			continue
		}
		labels[k] = v
	}
	env := make([]corev1.EnvVar, 0, len(req.Env))
	for k, v := range req.Env {
		env = append(env, corev1.EnvVar{Name: k, Value: v})
	}
	container := corev1.Container{Name: req.Name, Image: req.Image, Env: env}
	if req.ContainerPort > 0 {
		container.Ports = []corev1.ContainerPort{{ContainerPort: req.ContainerPort, Protocol: corev1.ProtocolTCP}}
	}
	obj := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: req.Name, Namespace: req.Namespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": req.Name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{container}},
			},
		},
	}
	created, err := c.cs.AppsV1().Deployments(req.Namespace).Create(ctx, obj, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	return &Workload{
		Cluster: c.Name, Namespace: created.Namespace, Kind: "deployment", Name: created.Name,
		DesiredReplicas: replicas,
		Images:          deploymentImages(created.Spec.Template.Spec.Containers),
		Created:         created.CreationTimestamp.Time,
		Labels:          created.Labels,
	}, nil
}

// Scale 调整副本数；daemonset 不支持副本数调整。
func (c *Client) Scale(ctx context.Context, namespace, kind, name string, replicas int32) (*Workload, error) {
	if replicas < 0 {
		return nil, fmt.Errorf("replicas must be >= 0")
	}
	switch normalizeKind(kind) {
	case "statefulset":
		obj, err := c.cs.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		obj.Spec.Replicas = &replicas
		updated, err := c.cs.AppsV1().StatefulSets(namespace).Update(ctx, obj, metav1.UpdateOptions{})
		if err != nil {
			return nil, err
		}
		return &Workload{
			Cluster: c.Name, Namespace: updated.Namespace, Kind: "statefulset", Name: updated.Name,
			DesiredReplicas: replicas,
			ReadyReplicas:   updated.Status.ReadyReplicas,
			Images:          deploymentImages(updated.Spec.Template.Spec.Containers),
			Created:         updated.CreationTimestamp.Time,
			Labels:          updated.Labels,
		}, nil
	case "daemonset":
		return nil, fmt.Errorf("daemonset 的副本数由节点数决定，不支持扩缩容")
	default:
		obj, err := c.cs.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		obj.Spec.Replicas = &replicas
		updated, err := c.cs.AppsV1().Deployments(namespace).Update(ctx, obj, metav1.UpdateOptions{})
		if err != nil {
			return nil, err
		}
		return &Workload{
			Cluster: c.Name, Namespace: updated.Namespace, Kind: "deployment", Name: updated.Name,
			DesiredReplicas:   replicas,
			ReadyReplicas:     updated.Status.ReadyReplicas,
			AvailableReplicas: updated.Status.AvailableReplicas,
			Images:            deploymentImages(updated.Spec.Template.Spec.Containers),
			Created:           updated.CreationTimestamp.Time,
			Labels:            updated.Labels,
		}, nil
	}
}

// Restart 通过写入重启注解触发滚动重建（与 kubectl rollout restart 等价）。
func (c *Client) Restart(ctx context.Context, namespace, kind, name string) error {
	now := time.Now().Format(time.RFC3339)
	switch normalizeKind(kind) {
	case "statefulset":
		obj, err := c.cs.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		obj.Spec.Template.Annotations = withRestartedAt(obj.Spec.Template.Annotations, now)
		_, err = c.cs.AppsV1().StatefulSets(namespace).Update(ctx, obj, metav1.UpdateOptions{})
		return err
	case "daemonset":
		obj, err := c.cs.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		obj.Spec.Template.Annotations = withRestartedAt(obj.Spec.Template.Annotations, now)
		_, err = c.cs.AppsV1().DaemonSets(namespace).Update(ctx, obj, metav1.UpdateOptions{})
		return err
	default:
		obj, err := c.cs.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		obj.Spec.Template.Annotations = withRestartedAt(obj.Spec.Template.Annotations, now)
		_, err = c.cs.AppsV1().Deployments(namespace).Update(ctx, obj, metav1.UpdateOptions{})
		return err
	}
}

func withRestartedAt(in map[string]string, at string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	out["kubectl.kubernetes.io/restartedAt"] = at
	return out
}

// Delete 删除工作负载。
func (c *Client) Delete(ctx context.Context, namespace, kind, name string) error {
	switch normalizeKind(kind) {
	case "statefulset":
		return c.cs.AppsV1().StatefulSets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case "daemonset":
		return c.cs.AppsV1().DaemonSets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	default:
		return c.cs.AppsV1().Deployments(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	}
}

func normalizeKind(kind string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" {
		return "deployment"
	}
	return k
}

// Pod 是 Pod 摘要。
type Pod struct {
	Cluster      string
	Namespace    string
	Name         string
	Phase        string
	Node         string
	IP           string
	RestartCount int32
	Images       []string
	Created      time.Time
	StatusReason string
}

// ListPods 返回命名空间内的 Pod；workload 非空时按名称前缀或 app 标签过滤。
func (c *Client) ListPods(ctx context.Context, namespace, workload string) ([]Pod, error) {
	list, err := c.cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]Pod, 0, len(list.Items))
	for _, item := range list.Items {
		if workload != "" && !strings.HasPrefix(item.Name, workload+"-") && item.Labels["app"] != workload {
			continue
		}
		restarts := int32(0)
		for _, s := range item.Status.ContainerStatuses {
			restarts += s.RestartCount
		}
		images := make([]string, 0, len(item.Spec.Containers))
		for _, ct := range item.Spec.Containers {
			images = append(images, ct.Image)
		}
		out = append(out, Pod{
			Cluster: c.Name, Namespace: item.Namespace, Name: item.Name,
			Phase: string(item.Status.Phase), Node: item.Spec.NodeName, IP: item.Status.PodIP,
			RestartCount: restarts, Images: images, Created: item.CreationTimestamp.Time,
			StatusReason: item.Status.Reason,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// DeletePod 删除 Pod。
func (c *Client) DeletePod(ctx context.Context, namespace, name string) error {
	return c.cs.CoreV1().Pods(namespace).Delete(ctx, name, metav1.DeleteOptions{})
}

// PodIssues 汇总工作负载下 Pod 的异常原因，供发布失败时把「健康检查不通」
// 还原成可读的根因（镜像拉不下来、容器起不来、探针不过等）。
// 没有异常时返回空串。
func (c *Client) PodIssues(ctx context.Context, namespace, workload string) string {
	summary, _ := c.PodDiagnosis(ctx, namespace, workload)
	return summary
}

// PodDiagnosis 返回异常摘要与失败容器的日志尾部。
// 摘要进发布错误信息，日志尾部进发布日志（错误信息里只放几行，避免刷屏）。
func (c *Client) PodDiagnosis(ctx context.Context, namespace, workload string) (string, string) {
	list, err := c.cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", ""
	}
	var (
		lines   []string
		tails   []string
		logPods int
		problem []string
	)
	for _, item := range list.Items {
		if workload != "" && !strings.HasPrefix(item.Name, workload+"-") && item.Labels["app"] != workload {
			continue
		}
		bad := false
		for _, cs := range item.Status.ContainerStatuses {
			if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
				lines = append(lines, fmt.Sprintf("Pod %s 容器 %s 等待中：%s（%s）",
					item.Name, cs.Name, cs.State.Waiting.Reason, strings.TrimSpace(cs.State.Waiting.Message)))
				bad = true
				continue
			}
			if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
				lines = append(lines, fmt.Sprintf("Pod %s 容器 %s 已退出：exit=%d %s",
					item.Name, cs.Name, cs.State.Terminated.ExitCode, strings.TrimSpace(cs.State.Terminated.Reason)))
				bad = true
				continue
			}
			if !cs.Ready && cs.State.Running != nil {
				lines = append(lines, fmt.Sprintf("Pod %s 容器 %s 运行中但未就绪（重启 %d 次）",
					item.Name, cs.Name, cs.RestartCount))
				bad = true
			}
		}
		if len(item.Status.ContainerStatuses) == 0 && item.Status.Phase != "Running" {
			lines = append(lines, fmt.Sprintf("Pod %s 阶段 %s %s", item.Name, item.Status.Phase, item.Status.Reason))
			bad = true
		}
		if bad {
			problem = append(problem, item.Name)
		}
	}
	// 只为异常 Pod 取日志，最多两个，tail 40 行足够看出启动失败原因。
	for _, pod := range problem {
		if logPods >= 2 {
			break
		}
		rc, err := c.PodLogs(ctx, namespace, pod, "", 40, false, false)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(rc, 8<<10))
		_ = rc.Close()
		text := strings.TrimSpace(string(raw))
		if text == "" {
			continue
		}
		tails = append(tails, fmt.Sprintf("--- Pod %s 最近日志 ---\n%s", pod, text))
		logPods++
	}
	if len(lines) > 3 {
		lines = lines[:3]
	}
	return strings.Join(lines, "；"), strings.Join(tails, "\n")
}

// PodLogs 打开 Pod 日志流。
func (c *Client) PodLogs(ctx context.Context, namespace, name, container string, tail int, timestamps, follow bool) (io.ReadCloser, error) {
	opts := &corev1.PodLogOptions{Container: container, Follow: follow, Timestamps: timestamps}
	if tail > 0 {
		t := int64(tail)
		opts.TailLines = &t
	}
	return c.cs.CoreV1().Pods(namespace).GetLogs(name, opts).Stream(ctx)
}

// ExecPodResult 是 Pod 内一次性命令的执行结果。
type ExecPodResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// ExecPod 在 Pod 容器内执行一次性命令（SPDY，非交互）。
func (c *Client) ExecPod(ctx context.Context, namespace, name, container string, cmd []string, timeout time.Duration) (*ExecPodResult, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	req := c.cs.CoreV1().RESTClient().Get().
		Namespace(namespace).
		Resource("pods").
		Name(name).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: container,
			Command:   cmd,
			Stdout:    true,
			Stderr:    true,
			TTY:       false,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(c.cfg, "POST", req.URL())
	if err != nil {
		return nil, fmt.Errorf("init pod exec: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	result := &ExecPodResult{}
	err = executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: &stdout,
		Stderr: &stderr,
	})
	result.Stdout, result.Stderr = stdout.String(), stderr.String()
	if err != nil {
		var codeErr exec.CodeExitError
		if e, ok := err.(exec.CodeExitError); ok {
			codeErr = e
		}
		if codeErr.Code != 0 {
			result.ExitCode = codeErr.Code
			return result, nil
		}
		return result, fmt.Errorf("pod exec: %w", err)
	}
	return result, nil
}

// K8sEvent 是事件摘要。
type K8sEvent struct {
	Time      time.Time
	Type      string
	Reason    string
	Object    string
	Message   string
	Count     int32
	Namespace string
}

// ListEvents 返回事件列表（namespace 为空时查全集群），按时间倒序。
func (c *Client) ListEvents(ctx context.Context, namespace string, limit int) ([]K8sEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	list, err := c.cs.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]K8sEvent, 0, len(list.Items))
	for _, item := range list.Items {
		var ts time.Time
		if item.LastTimestamp.Time.IsZero() {
			ts = item.EventTime.Time
		} else {
			ts = item.LastTimestamp.Time
		}
		out = append(out, K8sEvent{
			Time: ts, Type: item.Type, Reason: item.Reason,
			Object:  item.InvolvedObject.Kind + "/" + item.InvolvedObject.Name,
			Message: item.Message, Count: item.Count, Namespace: item.Namespace,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
