package conf

import "testing"

func TestRegistryRepoRef(t *testing.T) {
	cases := []struct {
		name  string
		reg   RegistryConfig
		image string
		want  string
	}{
		{
			name:  "带项目时取末段仓库名",
			reg:   RegistryConfig{URL: "172.17.0.1:5000", Project: "fastarch"},
			image: "airepo/fastarch",
			want:  "172.17.0.1:5000/fastarch/fastarch",
		},
		{
			name:  "裸仓库名直接用",
			reg:   RegistryConfig{URL: "harbor.example.com/", Project: "app"},
			image: "demo-web",
			want:  "harbor.example.com/app/demo-web",
		},
		{
			name:  "未配 url 时不生成",
			reg:   RegistryConfig{Project: "fastarch"},
			image: "airepo/fastarch",
			want:  "",
		},
		{
			name:  "项目留空默认 fastarch",
			reg:   RegistryConfig{URL: "172.17.0.1:5000"},
			image: "airepo/fastarch",
			want:  "172.17.0.1:5000/fastarch/fastarch",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.reg.RepoRef(c.image); got != c.want {
				t.Fatalf("RepoRef()=%q，期望 %q", got, c.want)
			}
		})
	}
}

func TestRegistryEnabled(t *testing.T) {
	if (RegistryConfig{}).Enabled() {
		t.Fatal("空配置不该启用仓库")
	}
	if !(RegistryConfig{URL: "172.17.0.1:5000"}).Enabled() {
		t.Fatal("配了 URL 应启用仓库")
	}
}
