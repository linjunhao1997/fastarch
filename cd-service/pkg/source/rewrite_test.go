package source

import "testing"

// 自建 Git 控制台常写成 127.0.0.1：浏览器能开，集群里的服务打不通。
// 配了 clone_base 后，回环地址要换成服务端可达的 host，其余地址不动。
func TestRewriteLoopback(t *testing.T) {
	tests := []struct {
		name   string
		repo   string
		base   string
		expect string
	}{
		{
			name:   "loopback rewritten",
			repo:   "http://127.0.0.1:3000/admin/fastarch.git",
			base:   "http://172.17.0.1:3000",
			expect: "http://172.17.0.1:3000/admin/fastarch.git",
		},
		{
			name:   "localhost rewritten",
			repo:   "http://localhost:3000/admin/fastarch.git",
			base:   "http://172.17.0.1:3000",
			expect: "http://172.17.0.1:3000/admin/fastarch.git",
		},
		{
			name:   "public host untouched",
			repo:   "https://github.com/owner/api.git",
			base:   "http://172.17.0.1:3000",
			expect: "https://github.com/owner/api.git",
		},
		{
			name:   "no base untouched",
			repo:   "http://127.0.0.1:3000/admin/fastarch.git",
			base:   "",
			expect: "http://127.0.0.1:3000/admin/fastarch.git",
		},
		{
			name:   "bare host untouched",
			repo:   "github.com/linjunhao1997/fastarch",
			base:   "http://172.17.0.1:3000",
			expect: "github.com/linjunhao1997/fastarch",
		},
		{
			name:   "ssh untouched",
			repo:   "git@github.com:owner/api.git",
			base:   "http://172.17.0.1:3000",
			expect: "git@github.com:owner/api.git",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := RewriteCloneBase(test.repo, test.base)
			if got != test.expect {
				t.Fatalf("RewriteCloneBase(%q, %q) = %q, want %q", test.repo, test.base, got, test.expect)
			}
		})
	}
}
