package k8s

import (
	"strings"
	"testing"
)

// 期望 YAML 必须与真正 apply 的清单一致：副本数、端口、探针、域名都要带上。
func TestRenderAppYAML(t *testing.T) {
	out, err := RenderAppYAML(AppSpec{
		Namespace:     "fastarch-platform",
		Name:          "demo",
		Image:         "172.17.0.1:5000/fastarch/demo:sha-abc",
		Version:       "sha-abc",
		Replicas:      3,
		ContainerPort: 8080,
		ServicePort:   80,
		HealthPath:    "/healthz",
		IngressHost:   "demo.fastarch.local",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	wants := []string{
		"kind: Deployment",
		"kind: Service",
		"kind: Ingress",
		"namespace: fastarch-platform",
		"replicas: 3",
		"image: 172.17.0.1:5000/fastarch/demo:sha-abc",
		"containerPort: 8080",
		"port: 80",
		"path: /healthz",
		"host: demo.fastarch.local",
		"name: APP_VERSION",
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("期望 YAML 缺少 %q:\n%s", want, out)
		}
	}
}

// 副本数与端口留空时必须落成 1/80，保证预览与 apply 结果一致。
func TestRenderAppYAMLDefaults(t *testing.T) {
	out, err := RenderAppYAML(AppSpec{Namespace: "ns", Name: "app", Image: "img:1"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{"replicas: 1", "containerPort: 80", "port: 80"} {
		if !strings.Contains(out, want) {
			t.Fatalf("默认值缺失 %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "kind: Ingress") {
		t.Fatalf("没配域名时不应渲染 Ingress:\n%s", out)
	}
}
