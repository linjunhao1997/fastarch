package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 没有合法 traceparent 时，网关要自己生成一条并回写，保证每条请求都有 trace。
func TestTraceMiddlewareGeneratesWhenMissing(t *testing.T) {
	var forwarded string
	h := TraceMiddleware("test-gateway")(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Get(HeaderTraceParent)
	}))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	resp := rr.Header().Get(HeaderTraceParent)
	if !validTraceParent(resp) {
		t.Fatalf("response traceparent invalid: %q", resp)
	}
	if !validTraceParent(forwarded) {
		t.Fatalf("request header not propagated: %q", forwarded)
	}
	if traceID(resp) != traceID(forwarded) {
		t.Fatalf("request/response trace mismatch: %q vs %q", forwarded, resp)
	}
}

// 上游带了合规 traceparent 时必须沿用它的 trace-id（跨系统串联），span-id 可以换新。
func TestTraceMiddlewareKeepsUpstreamTraceID(t *testing.T) {
	const upstream = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	h := TraceMiddleware("test-gateway")(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(HeaderTraceParent, upstream)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	resp := rr.Header().Get(HeaderTraceParent)
	if !validTraceParent(resp) {
		t.Fatalf("response traceparent invalid: %q", resp)
	}
	if got := traceID(resp); got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("trace-id not inherited: %q", got)
	}
}

// 非法值（大写、全 0、长度错、版本非 00）要判为无效，改由网关生成。
func TestValidTraceParent(t *testing.T) {
	cases := map[string]bool{
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01": true,
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01": false, // 大写
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01": false, // 全 0 trace-id
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01": false, // 全 0 span-id
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01": false, // 版本非 00
		"00-4bf92f3577b34da6a3ce929d0e0e473-00f067aa0ba902b7-01":  false, // 长度错
		"":   false,
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7":    false, // 缺 flags
	}
	for v, want := range cases {
		if got := validTraceParent(v); got != want {
			t.Errorf("validTraceParent(%q)=%v want %v", v, got, want)
		}
	}
}

func traceID(tp string) string {
	parts := strings.Split(tp, "-")
	if len(parts) != 4 {
		return ""
	}
	return parts[1]
}
