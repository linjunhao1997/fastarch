package release

import (
	"testing"

	"cd-service/conf"
	"cd-service/pkg/model"
)

func testPipeline() model.Pipeline {
	return model.Pipeline{Code: "demo-web", ContainerPort: 80, HealthPath: "/healthz"}
}

func testEnv() model.Environment {
	return model.Environment{Code: "dev", Port: 18098, URL: "http://127.0.0.1:18098"}
}

func TestDeploySpecK8sCarriesNamespaceAndIngress(t *testing.T) {
	cfg := &conf.Config{}
	cfg.Runtime.CLI = "k8s"
	cfg.Control.IngressDomain = "fastarch.local"
	cfg.Control.IngressPort = 8080
	m := &Manager{cfg: cfg}

	spec := m.deploySpec(testPipeline(), testEnv(), "1.0.3", "airepo/demo-web:1.0.3")
	if spec.Namespace != "fastarch-dev" {
		t.Errorf("namespace = %q", spec.Namespace)
	}
	if spec.IngressHost != "demo-web.fastarch.local" {
		t.Errorf("ingress host = %q", spec.IngressHost)
	}
	if spec.HealthPath != "/healthz" {
		t.Errorf("health path = %q", spec.HealthPath)
	}
	if spec.ContainerName != "cicd-demo-web-dev" {
		t.Errorf("container name = %q", spec.ContainerName)
	}

	v := m.verifySpec(testPipeline(), testEnv())
	if v.URL != "http://127.0.0.1:8080/healthz" {
		t.Errorf("verify url = %q", v.URL)
	}
	if v.Host != "demo-web.fastarch.local" {
		t.Errorf("verify host = %q", v.Host)
	}
}

func TestDeploySpecDockerKeepsHostPort(t *testing.T) {
	cfg := &conf.Config{}
	cfg.Runtime.CLI = "docker"
	m := &Manager{cfg: cfg}

	spec := m.deploySpec(testPipeline(), testEnv(), "1.0.3", "airepo/demo-web:1.0.3")
	if spec.Namespace != "" || spec.IngressHost != "" {
		t.Errorf("docker spec 不应带 k8s 字段：%+v", spec)
	}
	if spec.HostPort != 18098 || spec.ContainerPort != 80 {
		t.Errorf("ports = %d/%d", spec.HostPort, spec.ContainerPort)
	}

	v := m.verifySpec(testPipeline(), testEnv())
	if v.URL != "http://127.0.0.1:18098/healthz" || v.Host != "" {
		t.Errorf("verify = %+v", v)
	}
}

func TestK8sVerifyDefaultPortIs80(t *testing.T) {
	cfg := &conf.Config{}
	cfg.Runtime.CLI = "k8s"
	m := &Manager{cfg: cfg}
	v := m.verifySpec(testPipeline(), testEnv())
	if v.URL != "http://127.0.0.1:80/healthz" {
		t.Errorf("verify url = %q", v.URL)
	}
	if v.Host != "demo-web.fastarch.local" {
		t.Errorf("verify host = %q", v.Host)
	}
}
