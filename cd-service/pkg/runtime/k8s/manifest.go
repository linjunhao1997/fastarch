package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RenderAppYAML 按期望状态渲染将要 apply 的清单（Deployment + Service[ + Ingress]）。
// 只渲染不提交，用于控制台里「期望 YAML」与实际对象对照。
func RenderAppYAML(spec AppSpec) (string, error) {
	if strings.TrimSpace(spec.Name) == "" {
		return "", fmt.Errorf("k8s render: name 不能为空")
	}
	spec = spec.withDefaults()
	labels := appLabels(spec.Name)

	objects := []any{buildDeployment(spec, labels), buildService(spec, labels)}
	if ing := buildIngress(spec); ing != nil {
		objects = append(objects, ing)
	}

	var docs []string
	for _, obj := range objects {
		text, err := toYAML(obj)
		if err != nil {
			return "", err
		}
		docs = append(docs, strings.TrimRight(text, "\n"))
	}
	return strings.Join(docs, "\n---\n") + "\n", nil
}

// ManifestYAML 回读集群里真实对象的 YAML；kind 为空按 deployment 处理。
// managedFields 属于服务端记账信息，这里剔除，避免噪声淹没真正的配置差异。
func (c *Client) ManifestYAML(ctx context.Context, namespace, kind, name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "deployment":
		obj, err := c.cs.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		obj.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"}
		obj.ManagedFields = nil
		return toYAML(obj)
	case "statefulset":
		obj, err := c.cs.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		obj.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: "StatefulSet"}
		obj.ManagedFields = nil
		return toYAML(obj)
	case "daemonset":
		obj, err := c.cs.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		obj.TypeMeta = metav1.TypeMeta{APIVersion: "apps/v1", Kind: "DaemonSet"}
		obj.ManagedFields = nil
		return toYAML(obj)
	case "service":
		obj, err := c.cs.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		obj.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Service"}
		obj.ManagedFields = nil
		return toYAML(obj)
	case "ingress":
		obj, err := c.cs.NetworkingV1().Ingresses(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		obj.TypeMeta = metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"}
		obj.ManagedFields = nil
		return toYAML(obj)
	}
	return "", fmt.Errorf("k8s manifest: 不支持的 kind %q", kind)
}

// toYAML 走 JSON 中转：所有 K8s 对象都有 json tag，转成通用结构再序列化成 YAML。
func toYAML(obj any) (string, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return "", fmt.Errorf("marshal json: %w", err)
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return "", fmt.Errorf("unmarshal json: %w", err)
	}
	out, err := yaml.Marshal(generic)
	if err != nil {
		return "", fmt.Errorf("marshal yaml: %w", err)
	}
	return string(out), nil
}
