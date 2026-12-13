package conf

import "testing"

// 详情链接：配了 console_url 就照用（控制台走端口转发时唯一能点开的形态），
// 否则退回 ingress 域名拼装。
func TestNotifyDetailURL(t *testing.T) {
	cases := []struct {
		name string
		n    NotifyConfig
		want string
	}{
		{
			name: "配了 console_url 优先",
			n:    NotifyConfig{ConsoleURL: "http://172.28.29.231:8090"},
			want: "http://172.28.29.231:8090/cd/releases/87",
		},
		{
			name: "console_url 末尾带斜杠也不重复",
			n:    NotifyConfig{ConsoleURL: "http://172.28.29.231:8090/"},
			want: "http://172.28.29.231:8090/cd/releases/87",
		},
		{
			name: "退回 ingress 域名",
			n:    NotifyConfig{},
			want: "http://console.fastarch.local:18080/cd/releases/87",
		},
		{
			name: "都没有时不拼",
			n:    NotifyConfig{},
			want: "",
		},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			domain, port := "fastarch.local", 18080
			if i == 3 {
				domain, port = "", 0
			}
			if got := c.n.DetailURL(domain, port, 87); got != c.want {
				t.Fatalf("DetailURL()=%q，期望 %q", got, c.want)
			}
		})
	}
}

// on_success：空=不通知，all=全通知，其它值按环境 code 精确匹配。
func TestNotifySuccessScoped(t *testing.T) {
	cases := []struct {
		onSuccess string
		env       string
		want      bool
	}{
		{"", "dev", false},
		{"all", "dev", true},
		{"prod", "dev", false},
		{"prod", "prod", true},
		{" dev ", "dev", true},
	}
	for _, c := range cases {
		n := NotifyConfig{OnSuccess: c.onSuccess}
		if got := n.SuccessScoped(c.env); got != c.want {
			t.Fatalf("on_success=%q env=%q → %v，期望 %v", c.onSuccess, c.env, got, c.want)
		}
	}
}

func TestNotifyEnabled(t *testing.T) {
	if (NotifyConfig{}).Enabled() {
		t.Fatal("没有 webhook 不应启用通知")
	}
	if !(NotifyConfig{Webhook: "https://open.feishu.cn/open-apis/bot/v2/hook/x"}).Enabled() {
		t.Fatal("配了 webhook 应启用通知")
	}
}
