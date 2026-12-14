package k8s

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// EnsureDockerConfigSecret 在目标命名空间确保存在一个 dockerconfigjson 拉取凭据。
//
// 目标命名空间通常是发布时新建的（如 fastarch-tdev），不会有平台命名空间里那份
// 手工建的 Secret；缺失时 Pod 只报 ImagePullBackOff + FailedToRetrieveImagePullSecret。
// 有账号密码就自己写一份，凭据只落在集群里，不落数据库。
func (c *Client) EnsureDockerConfigSecret(ctx context.Context, namespace, name, registry, username, password string) error {
	if namespace == "" || name == "" || registry == "" || username == "" {
		return nil
	}
	payload := map[string]any{
		"auths": map[string]any{
			registry: map[string]string{
				"username": username,
				"password": password,
				"auth":     base64.StdEncoding.EncodeToString([]byte(username + ":" + password)),
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: raw},
	}
	if _, err := c.cs.CoreV1().Secrets(namespace).Create(ctx, secret, metav1.CreateOptions{}); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
		if _, err := c.cs.CoreV1().Secrets(namespace).Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	return nil
}

// AppSpec 是一次「把镜像发成一个可访问应用」的输入。
type AppSpec struct {
	Namespace     string
	Name          string
	Image         string
	Version       string
	ContainerPort int
	HealthPath    string
	IngressHost   string
	// ServicePort 是 Service 暴露端口，Ingress 回源用它；留空默认 80。
	ServicePort int
	// ImagePullSecret 是私有仓库拉取凭据的 Secret 名（同命名空间），留空则沿用命名空间默认 SA 的配置。
	ImagePullSecret string
	// Replicas 是期望副本数，<=0 时按 1 处理。
	Replicas int
	// Env 是额外注入的环境变量，与 APP_VERSION 一起进容器。
	Env map[string]string
	// ResourcesJSON 是资源配额的 JSON（corev1.ResourceRequirements 结构），空表示不设。
	ResourcesJSON string
	// ExtraLabels 合并进对象与 Pod 模板标签。
	ExtraLabels map[string]string
	// WorkloadOnly 表示只更新 Deployment 的镜像，不碰 Service/Ingress。
	// monorepo 发布平台自有服务时用它：那些 Service 是多端口的（http+grpc），
	// 由 deploy/*-app.yaml 维护，让 cd 重建会把端口定义冲掉。
	WorkloadOnly bool
	ExtraLabels map[string]string
}

// withDefaults 把留空的端口、副本数补成默认值，保证 apply 与渲染结果一致。
func (spec AppSpec) withDefaults() AppSpec {
	if spec.ServicePort <= 0 {
		spec.ServicePort = 80
	}
	if spec.ContainerPort <= 0 {
		spec.ContainerPort = spec.ServicePort
	}
	if spec.Replicas <= 0 {
		spec.Replicas = 1
	}
	return spec
}

func appLabels(name string) map[string]string {
	return map[string]string{"app": name, "app.kubernetes.io/managed-by": "fastarch-cd"}
}

// mergeLabels 把期望状态里的额外标签并进基础标签（不覆盖 app / managed-by）。
func mergeLabels(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return out
}

// containerEnv 拼出容器环境变量：APP_VERSION 固定在前，其余按 key 排序，保证渲染结果稳定。
func containerEnv(spec AppSpec) []corev1.EnvVar {
	env := []corev1.EnvVar{{Name: "APP_VERSION", Value: spec.Version}}
	keys := make([]string, 0, len(spec.Env))
	for k := range spec.Env {
		if k == "" || k == "APP_VERSION" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, corev1.EnvVar{Name: k, Value: spec.Env[k]})
	}
	return env
}

// DeployApp 幂等地把应用发布到集群：命名空间 → Deployment → Service → Ingress。
// 已存在的对象做原地更新（Deployment 换镜像、Service 保留 ClusterIP、Ingress 换 host），
// 因此同一流水线重复发布会滚动更新而不是重建。
func (c *Client) DeployApp(ctx context.Context, spec AppSpec) error {
	if spec.Namespace == "" || spec.Name == "" || spec.Image == "" {
		return fmt.Errorf("k8s deploy: namespace/name/image 均不能为空")
	}
	spec = spec.withDefaults()
	labels := appLabels(spec.Name)

	if err := c.ensureNamespace(ctx, spec.Namespace); err != nil {
		return err
	}
	if err := c.applyDeployment(ctx, spec, labels); err != nil {
		return fmt.Errorf("apply deployment: %w", err)
	}
	if spec.WorkloadOnly {
		return nil
	}
	if err := c.applyService(ctx, spec, labels); err != nil {
		return fmt.Errorf("apply service: %w", err)
	}
	if err := c.applyIngress(ctx, spec); err != nil {
		return fmt.Errorf("apply ingress: %w", err)
	}
	return nil
}

func (c *Client) ensureNamespace(ctx context.Context, name string) error {
	_, err := c.cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get namespace: %w", err)
	}
	_, err = c.cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: map[string]string{"app.kubernetes.io/managed-by": "fastarch-cd"},
		},
	}, metav1.CreateOptions{})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create namespace: %w", err)
	}
	return nil
}

// imagePullSecrets 把 Secret 名包成 PodSpec 需要的结构；空名表示不额外指定。
func imagePullSecrets(name string) []corev1.LocalObjectReference {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	return []corev1.LocalObjectReference{{Name: name}}
}

// buildDeployment 由 spec 渲染 Deployment；apply 与「期望 YAML」预览共用同一份逻辑。
func buildDeployment(spec AppSpec, labels map[string]string) *appsv1.Deployment {
	replicas := int32(spec.Replicas)
	labels = mergeLabels(labels, spec.ExtraLabels)
	container := corev1.Container{
		Name:            spec.Name,
		Image:           spec.Image,
		ImagePullPolicy: corev1.PullIfNotPresent,
		Env:             containerEnv(spec),
		Ports:           []corev1.ContainerPort{{ContainerPort: int32(spec.ContainerPort), Protocol: corev1.ProtocolTCP}},
	}
	if strings.TrimSpace(spec.ResourcesJSON) != "" {
		var resources corev1.ResourceRequirements
		if err := json.Unmarshal([]byte(spec.ResourcesJSON), &resources); err == nil {
			container.Resources = resources
		}
	}
	if spec.HealthPath != "" {
		container.ReadinessProbe = &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path: spec.HealthPath,
					Port: intstr.FromInt32(int32(spec.ContainerPort)),
				},
			},
			InitialDelaySeconds: 2,
			PeriodSeconds:       5,
		}
	}
	return &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: metav1.ObjectMeta{Name: spec.Name, Namespace: spec.Namespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": spec.Name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Containers:       []corev1.Container{container},
					ImagePullSecrets: imagePullSecrets(spec.ImagePullSecret),
				},
			},
		},
	}
}

// buildService 由 spec 渲染 Service。
func buildService(spec AppSpec, labels map[string]string) *corev1.Service {
	return &corev1.Service{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: metav1.ObjectMeta{Name: spec.Name, Namespace: spec.Namespace, Labels: labels},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: map[string]string{"app": spec.Name},
			Ports: []corev1.ServicePort{{
				Name:       "http",
				Port:       int32(spec.ServicePort),
				TargetPort: intstr.FromInt32(int32(spec.ContainerPort)),
				Protocol:   corev1.ProtocolTCP,
			}},
		},
	}
}

// buildIngress 由 spec 渲染 Ingress；没配域名时返回 nil。
func buildIngress(spec AppSpec) *networkingv1.Ingress {
	if spec.IngressHost == "" {
		return nil
	}
	pathType := networkingv1.PathTypePrefix
	className := "nginx"
	return &networkingv1.Ingress{
		TypeMeta: metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"},
		ObjectMeta: metav1.ObjectMeta{
			Name:      spec.Name,
			Namespace: spec.Namespace,
			Labels:    appLabels(spec.Name),
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: &className,
			Rules: []networkingv1.IngressRule{{
				Host: spec.IngressHost,
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/",
							PathType: &pathType,
							Backend: networkingv1.IngressBackend{
								Service: &networkingv1.IngressServiceBackend{
									Name: spec.Name,
									Port: networkingv1.ServiceBackendPort{Number: int32(spec.ServicePort)},
								},
							},
						}},
					},
				},
			}},
		},
	}
}

func (c *Client) applyDeployment(ctx context.Context, spec AppSpec, labels map[string]string) error {
	desired := buildDeployment(spec, labels)

	existing, err := c.cs.AppsV1().Deployments(spec.Namespace).Get(ctx, spec.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = c.cs.AppsV1().Deployments(spec.Namespace).Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	// 已存在的 Deployment 可能带着平台自己维护的配置（双容器、secretKeyRef、
	// OTEL 环境变量等）。发布只换镜像，不整块替换 Pod 模板，否则跑一次流水线
	// 就会把这些配置冲掉。
	existing.Labels = labels
	if desired.Spec.Replicas != nil {
		existing.Spec.Replicas = desired.Spec.Replicas
	}
	existingC := existing.Spec.Template.Spec.Containers
	desiredC := desired.Spec.Template.Spec.Containers
	switch {
	case len(existingC) == len(desiredC):
		for i := range existingC {
			existingC[i].Image = desiredC[i].Image
			patchVersionEnv(&existingC[i], spec.Version)
		}
	case len(desiredC) == 1:
		// 一个镜像服务的多个容器（如 grpc/http 双容器）共用同一镜像。
		for i := range existingC {
			existingC[i].Image = desiredC[0].Image
			patchVersionEnv(&existingC[i], spec.Version)
		}
	default:
		// 对不上就退回整块替换，至少保证发布不被卡死。
		existing.Spec.Template = desired.Spec.Template
	}
	_, err = c.cs.AppsV1().Deployments(spec.Namespace).Update(ctx, existing, metav1.UpdateOptions{})
	return err
}

// patchVersionEnv 只改已有的 APP_VERSION，不新增变量，避免动到别人的模板。
func patchVersionEnv(c *corev1.Container, version string) {
	if version == "" {
		return
	}
	for i := range c.Env {
		if c.Env[i].Name == "APP_VERSION" {
			c.Env[i].Value = version
			c.Env[i].ValueFrom = nil
		}
	}
}

// WaitAvailable 等 Deployment 的可用副本达到期望值（新一代 ReplicaSet 且已就绪）。
// 发布后的「健康检查」用它：平台服务的 HTTP 探针可能被鉴权拦或没注册路由，
// 但副本就绪是发布成功与否最直接的证据。
func (c *Client) WaitAvailable(ctx context.Context, namespace, name string, replicas int32, timeout time.Duration) error {
	if replicas <= 0 {
		replicas = 1
	}
	deadline := time.Now().Add(timeout)
	var last string
	for {
		d, err := c.cs.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		last = fmt.Sprintf("generation=%d observed=%d updated=%d available=%d replicas=%d",
			d.Generation, d.Status.ObservedGeneration, d.Status.UpdatedReplicas, d.Status.AvailableReplicas, replicas)
		// updatedReplicas/availableReplicas 已经反映「新 ReplicaSet 起够了副本」；
		// observedGeneration 只是控制器处理到的代次，短暂落后一代并不代表没就绪，
		// 早期版本把它当硬条件会误判（generation=50 observed=49 但 updated/available 都=1）。
		if d.Status.UpdatedReplicas >= replicas && d.Status.AvailableReplicas >= replicas {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 %s/%s 就绪超时（%s）", namespace, name, last)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (c *Client) applyService(ctx context.Context, spec AppSpec, labels map[string]string) error {
	desired := buildService(spec, labels)
	existing, err := c.cs.CoreV1().Services(spec.Namespace).Get(ctx, spec.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = c.cs.CoreV1().Services(spec.Namespace).Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	// ClusterIP 与 ClusterIPs 不可变，保留原值后更新端口。
	desired.Spec.ClusterIP = existing.Spec.ClusterIP
	desired.Spec.ClusterIPs = existing.Spec.ClusterIPs
	desired.ResourceVersion = existing.ResourceVersion
	_, err = c.cs.CoreV1().Services(spec.Namespace).Update(ctx, desired, metav1.UpdateOptions{})
	return err
}

func (c *Client) applyIngress(ctx context.Context, spec AppSpec) error {
	desired := buildIngress(spec)
	if desired == nil {
		return nil
	}
	existing, err := c.cs.NetworkingV1().Ingresses(spec.Namespace).Get(ctx, spec.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = c.cs.NetworkingV1().Ingresses(spec.Namespace).Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	desired.ResourceVersion = existing.ResourceVersion
	_, err = c.cs.NetworkingV1().Ingresses(spec.Namespace).Update(ctx, desired, metav1.UpdateOptions{})
	return err
}

// DeleteApp 删除应用的 Deployment / Service / Ingress（命名空间保留，便于排障）。
func (c *Client) DeleteApp(ctx context.Context, namespace, name string) error {
	if err := c.cs.NetworkingV1().Ingresses(namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if err := c.cs.CoreV1().Services(namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if err := c.cs.AppsV1().Deployments(namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return nil
}
