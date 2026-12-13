package httpserver

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// HeaderTraceParent 是 W3C Trace Context 的传播头（HTTP 头大小写不敏感）。
const HeaderTraceParent = "traceparent"

// TraceMiddleware 在 HTTP 入口建立统一 trace，是「浏览器 → 网关 → gRPC」链路的起点：
//
//  1. 请求没有合法 traceparent 就生成一条（32 位 hex trace-id + 16 位 hex span-id），
//     保证每条 HTTP 请求都带 trace，不依赖客户端配合；
//  2. Extract 上游值并创建 gateway span；启用 SDK 时 span-id 会换新，做到每跳一个 span；
//  3. traceparent 写回请求头，grpc-gateway 的 IncomingHeaderMatcher 会把它转成 gRPC
//     metadata，后端服务据此沿用同一个 trace-id；
//  4. 响应头回写 traceparent，浏览器/curl 直接可读，用于错误提示与日志关联。
//
// 未初始化 TracerProvider 时 span 为 noop，中间件退化为「生成 + 透传 + 回写」，链路仍然成立。
func TraceMiddleware(serviceName string) func(http.Handler) http.Handler {
	tracer := otel.Tracer("fastarch/gateway")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !validTraceParent(r.Header.Get(HeaderTraceParent)) {
				r.Header.Set(HeaderTraceParent, newTraceParent())
			}

			ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
			ctx, span := tracer.Start(ctx, serviceName+" "+r.Method+" "+r.URL.Path,
				trace.WithSpanKind(trace.SpanKindServer))
			defer span.End()

			if span.SpanContext().IsValid() {
				// 用当前 span 覆盖请求头，下游拿到的是网关这一跳的父 span。
				otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(r.Header))
				w.Header().Set(HeaderTraceParent, formatTraceParent(span.SpanContext()))
			} else {
				// 无 SDK：保留入口生成/继承的合规值，原样回写。
				w.Header().Set(HeaderTraceParent, r.Header.Get(HeaderTraceParent))
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// newTraceParent 生成一条合法且全采样的 traceparent（flags=01）。
func newTraceParent() string {
	return fmt.Sprintf("00-%s-%s-01", randHex(32), randHex(16))
}

func formatTraceParent(sc trace.SpanContext) string {
	return fmt.Sprintf("00-%s-%s-%02x", sc.TraceID().String(), sc.SpanID().String(), uint8(sc.TraceFlags()))
}

// validTraceParent 按 W3C 3.2 节校验版本、长度、hex 与全 0 约束。
func validTraceParent(value string) bool {
	parts := strings.Split(strings.TrimSpace(value), "-")
	if len(parts) != 4 || parts[0] != "00" {
		return false
	}
	traceID, spanID, flags := parts[1], parts[2], parts[3]
	if len(traceID) != 32 || !isLowerHex(traceID) || isAllZero(traceID) {
		return false
	}
	if len(spanID) != 16 || !isLowerHex(spanID) || isAllZero(spanID) {
		return false
	}
	return len(flags) == 2 && isLowerHex(flags)
}

func isLowerHex(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			continue
		}
		return false
	}
	return true
}

func isAllZero(s string) bool {
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return true
}

func randHex(n int) string {
	buf := make([]byte, n/2)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", n-8) + "deadbeef"
	}
	return hex.EncodeToString(buf)
}
