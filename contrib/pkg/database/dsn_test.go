package database

import (
	"strings"
	"testing"
)

func TestNormalizeDSNAddsTimeouts(t *testing.T) {
	in := "root:pwd@tcp(127.0.0.1:3306)/cd_dev?charset=utf8mb4&parseTime=True&loc=Local"
	out := NormalizeDSN(in)
	for _, want := range []string{"timeout=5s", "readTimeout=30s", "writeTimeout=30s", "parseTime=true"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Fatalf("dsn %q missing %q", out, want)
		}
	}
}

func TestNormalizeDSNKeepsExplicitTimeouts(t *testing.T) {
	in := "root:pwd@tcp(127.0.0.1:3306)/cd_dev?timeout=2s&readTimeout=3s"
	out := NormalizeDSN(in)
	if !strings.Contains(out, "timeout=2s") || strings.Contains(out, "timeout=5s") {
		t.Fatalf("显式超时被覆盖：%q", out)
	}
	if !strings.Contains(out, "readTimeout=3s") {
		t.Fatalf("显式读超时被覆盖：%q", out)
	}
	if !strings.Contains(out, "writeTimeout=30s") {
		t.Fatalf("未配置的写超时应补默认值：%q", out)
	}
}

func TestNormalizeDSNInvalidPassThrough(t *testing.T) {
	in := "not-a-dsn"
	if got := NormalizeDSN(in); got != in {
		t.Fatalf("非法 DSN 应原样返回，得到 %q", got)
	}
}

// 日志里能看出连的是哪个库，但绝不能出现口令。
func TestRedactDSN(t *testing.T) {
	got := RedactDSN("root:secret@tcp(172.17.0.1:3306)/cd_dev?parseTime=True")
	if got != "172.17.0.1:3306/cd_dev" {
		t.Fatalf("RedactDSN=%q", got)
	}
	if strings.Contains(got, "secret") {
		t.Fatal("口令泄漏到日志")
	}
	if got := RedactDSN("not-a-dsn"); strings.Contains(got, "not-a-dsn") {
		t.Fatalf("非法 DSN 不应该原样落日志：%q", got)
	}
}
