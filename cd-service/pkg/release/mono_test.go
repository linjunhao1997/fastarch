package release

import (
	"strings"
	"testing"
)

func TestTagImage(t *testing.T) {
	cases := []struct{ in, version, want string }{
		{"airepo/fastarch-iam", "sha-abc1234", "airepo/fastarch-iam:sha-abc1234"},
		{"airepo/fastarch-iam:1", "sha-abc1234", "airepo/fastarch-iam:sha-abc1234"},
		{"172.17.0.1:5000/fastarch/iam", "sha-abc1234", "172.17.0.1:5000/fastarch/iam:sha-abc1234"},
		{"airepo/fastarch-iam@sha256:deadbeef", "sha-abc1234", "airepo/fastarch-iam@sha256:deadbeef"},
	}
	for _, c := range cases {
		if got := tagImage(c.in, c.version); got != c.want {
			t.Errorf("tagImage(%q)=%q, want %q", c.in, got, c.want)
		}
	}
}

func TestManifestMatches(t *testing.T) {
	if !manifestMatches("iam-service/main.go", []string{"iam-service"}) {
		t.Error("服务目录下的文件应命中")
	}
	if manifestMatches("sender-service/main.go", []string{"iam-service"}) {
		t.Error("别的服务目录不应命中")
	}
	if !manifestMatches("iam-service/main.go", []string{""}) {
		t.Error("空目录表示全仓库，应命中")
	}
	if manifestMatches("iam-service-extra/main.go", []string{"iam-service"}) {
		t.Error("前缀相同但不是同一目录，不应命中")
	}
}

func TestManifestParse(t *testing.T) {
	raw := `
services:
  iam:
    dir: iam-service
    image: airepo/fastarch-iam
    port: 18081
    build_args:
      SERVICE_NAME: iam-service
  console:
    dir: frontend-service/admin-web
    image: airepo/fastarch-console
    deploy: false
shared:
  - idl
`
	mf, err := parseManifest(raw)
	if err != nil {
		t.Fatalf("解析清单失败：%v", err)
	}
	if len(mf.Services) != 2 {
		t.Fatalf("服务数=%d, want 2", len(mf.Services))
	}
	if mf.Services["iam"].Port != 18081 || mf.Services["iam"].BuildArgs["SERVICE_NAME"] != "iam-service" {
		t.Errorf("iam 清单字段没读全：%+v", mf.Services["iam"])
	}
	if mf.Services["console"].deployEnabled() {
		t.Error("console 标了 deploy: false，应跳过部署")
	}
	if !mf.Services["iam"].deployEnabled() {
		t.Error("未写 deploy 的服务默认应部署")
	}
	if mf.Services["iam"].workloadName("iam") != "iam" {
		t.Error("workload 缺省应取服务名")
	}
}

func TestManifestRoot(t *testing.T) {
	if got := manifestRoot("fastarch.yaml"); got != "" {
		t.Errorf("根目录清单位于仓库根，got %q", got)
	}
	if got := manifestRoot("deploy/fastarch.yaml"); got != "deploy" {
		t.Errorf("嵌套清单位于 deploy，got %q", got)
	}
}

func TestReleaseImage(t *testing.T) {
	if got := releaseImage(nil); got != "-" {
		t.Errorf("空列表 got %q", got)
	}
	one := "172.17.0.1:5000/fastarch/fastarch-console:sha-dcfccaa"
	if got := releaseImage([]string{one}); got != one {
		t.Errorf("单镜像 got %q", got)
	}
	if got := releaseImage([]string{one, "b", "c"}); got != one+" (+2)" {
		t.Errorf("多镜像 got %q", got)
	}
	long := strings.Repeat("x", 300)
	if len(releaseImage([]string{long})) > 255 {
		t.Error("超长镜像引用应截断到 255")
	}
}
