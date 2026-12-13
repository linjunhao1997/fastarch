package grpclib

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const (
	// TraceParent 是 W3C Trace Context 的传播头，HTTP header 与 gRPC metadata 同名。
	// 格式：00-<32 位 hex trace-id>-<16 位 hex span-id>-<2 位 hex flags>。
	TraceParent = "traceparent"
	// TraceState 是 W3C 的厂商状态头，不解析，原样透传。
	TraceState = "tracestate"
)

// traceIDContextKey 保存解析出的 trace-id，供日志与服务层读取。
type traceIDContextKey struct{}

// TraceIDInterceptor 用 W3C traceparent 统一服务端 trace 来源：
//
//  1. 已启用 OTel（otelgrpc StatsHandler 先于拦截器 Extract 并建 span）时，直接取
//     span context 的 trace-id，不再改写 metadata —— 传播交给 SDK；
//  2. 未启用 OTel 时，解析上游 traceparent；缺失或不合法就生成一条合规值，
//     保证下游与日志仍有统一 trace-id（span-id 保持上游值，不伪造父 span）。
//
// 说明：响应头 traceparent 由 HTTP 网关中间件统一回写（gwlib 也不再把它映射成
// 响应头），这里不再 grpc.SetHeader，避免同一个响应出现两个不同的 traceparent。
func TraceIDInterceptor(ctx context.Context, req interface{}, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		traceID := sc.TraceID().String()
		ctx = context.WithValue(ctx, traceIDContextKey{}, traceID)
		return handler(ctx, req)
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		md = metadata.New(nil)
	}
	traceID, spanID, flags, valid := parseTraceParent(md.Get(TraceParent))
	if !valid {
		traceID, spanID, flags = randomHex(32), randomHex(16), "01"
	}
	value := fmt.Sprintf("00-%s-%s-%s", traceID, spanID, flags)

	md = md.Copy()
	md.Set(TraceParent, value)
	ctx = metadata.NewIncomingContext(ctx, md)
	ctx = metadata.AppendToOutgoingContext(ctx, TraceParent, value)
	ctx = context.WithValue(ctx, traceIDContextKey{}, traceID)
	return handler(ctx, req)
}

// TraceIDFromContext 返回当前请求的 trace-id：优先取 OTel span，其次取拦截器解析结果；
// 都没有时返回空串。
func TraceIDFromContext(ctx context.Context) string {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		return sc.TraceID().String()
	}
	if v, ok := ctx.Value(traceIDContextKey{}).(string); ok {
		return v
	}
	return ""
}

// TraceParentFromContext 返回当前请求可回写给客户端的 traceparent；没有有效 trace 时返回空串。
func TraceParentFromContext(ctx context.Context) string {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		return formatSpanContext(sc)
	}
	if v, ok := ctx.Value(traceIDContextKey{}).(string); ok && v != "" {
		return fmt.Sprintf("00-%s-%s-01", v, randomHex(16))
	}
	return ""
}

// TraceIDFromMetadata 从 gRPC metadata 的 traceparent 解析 trace-id；无效返回空串。
// 供不在拦截器链上的组件（如鉴权日志）复用同一套解析规则。
func TraceIDFromMetadata(md metadata.MD) string {
	traceID, _, _, ok := parseTraceParent(md.Get(TraceParent))
	if !ok {
		return ""
	}
	return traceID
}

// formatSpanContext 把 SpanContext 拼成 W3C traceparent。
func formatSpanContext(sc trace.SpanContext) string {
	return fmt.Sprintf("00-%s-%s-%02x", sc.TraceID().String(), sc.SpanID().String(), uint8(sc.TraceFlags()))
}

// parseTraceParent 校验并拆分 traceparent（W3C Trace Context 3.2 节）：
// 版本必须是 00，trace-id/span-id 为定长小写 hex 且不能全 0，flags 为 2 位 hex。
func parseTraceParent(values []string) (traceID, spanID, flags string, ok bool) {
	if len(values) == 0 {
		return "", "", "", false
	}
	parts := strings.Split(strings.TrimSpace(values[0]), "-")
	if len(parts) != 4 || parts[0] != "00" {
		return "", "", "", false
	}
	traceID, spanID, flags = parts[1], parts[2], parts[3]
	if len(traceID) != 32 || !isLowerHex(traceID) || isAllZero(traceID) {
		return "", "", "", false
	}
	if len(spanID) != 16 || !isLowerHex(spanID) || isAllZero(spanID) {
		return "", "", "", false
	}
	if len(flags) != 2 || !isLowerHex(flags) {
		return "", "", "", false
	}
	return traceID, spanID, flags, true
}

func isLowerHex(s string) bool {
	for _, c := range s {
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			continue
		}
		return false
	}
	return s != ""
}

func isAllZero(s string) bool {
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return true
}

// randomHex 生成 n 位小写 hex 随机串（n 为偶数）。
func randomHex(n int) string {
	buf := make([]byte, n/2)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand 失败极罕见；退化到固定前缀仍是合法 hex，避免返回非法头。
		return strings.Repeat("0", n-8) + "deadbeef"
	}
	return hex.EncodeToString(buf)
}
