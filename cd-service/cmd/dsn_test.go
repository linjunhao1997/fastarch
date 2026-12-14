package cmd

import (
	"strings"
	"testing"
	"time"
)

func TestDSNWithTimeouts(t *testing.T) {
	in := "root:pwd@tcp(127.0.0.1:3306)/cd_dev?charset=utf8mb4&parseTime=True&loc=Local"
	out := dsnWithTimeouts(in)
	for _, want := range []string{"timeout=5s", "readTimeout=30s", "writeTimeout=30s", "parseTime=true"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Fatalf("dsn %q missing %q", out, want)
		}
	}
}

func TestDSNWithTimeoutsKeepsExplicit(t *testing.T) {
	in := "root:pwd@tcp(127.0.0.1:3306)/cd_dev?timeout=2s&readTimeout=3s"
	out := dsnWithTimeouts(in)
	if !strings.Contains(out, "timeout=2s") || strings.Contains(out, "timeout=5s") {
		t.Fatalf("显式超时被覆盖：%q", out)
	}
}

func TestDSNWithTimeoutsInvalidPassThrough(t *testing.T) {
	in := "not-a-dsn"
	if got := dsnWithTimeouts(in); got != in {
		t.Fatalf("非法 DSN 应原样返回，得到 %q", got)
	}
}

func TestRedactDSN(t *testing.T) {
	got := redactDSN("root:secret@tcp(172.17.0.1:3306)/cd_dev?parseTime=True")
	if got != "172.17.0.1:3306/cd_dev" {
		t.Fatalf("redactDSN=%q", got)
	}
	if strings.Contains(got, "secret") {
		t.Fatal("口令泄漏到日志")
	}
}

var _ = time.Second