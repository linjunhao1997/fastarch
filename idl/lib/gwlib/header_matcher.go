package gwlib

import (
	"fmt"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
)

const (
	HeaderTraceID       = "trace-id"
	HeaderTraceParent   = "traceparent"
	HeaderTraceState    = "tracestate"
	HeaderSetCookie     = "set-cookie"
	HeaderAuthorization = "Authorization"
)

// OriginalIncomingHeaderDict 是允许从 HTTP header 透传为 gRPC metadata 的白名单。
//
// traceparent / tracestate 是 W3C Trace Context 标准头：网关入口据此沿用上游 trace，
// 下游服务按 trace-id 关联日志与 span。trace-id 是早期自研头，保留一段时间做兼容。
var OriginalIncomingHeaderDict = map[string]struct{}{
	HeaderTraceID:     {},
	HeaderTraceParent: {},
	HeaderTraceState:  {},
}

func IncomingHeaderMatcher(key string) (string, bool) {
	if _, ok := OriginalIncomingHeaderDict[key]; ok {
		return key, ok
	}
	return "", false
}

// OriginalOutgoingHeaderDict 是 gRPC metadata 回写为 HTTP 响应头的白名单：
// 用原样头名而不是 Grpc-Metadata-<key>，浏览器和 curl 都能直接读。
//
// 注意：traceparent/tracestate 不放进来。响应头 traceparent 统一由 HTTP 网关的
// TraceMiddleware 回写（值来自本次请求的 span）；如果这里再映射一遍，gRPC 层
// 生成的 traceparent 会以第二个同名头出现，浏览器读到的 trace-id 就可能是错的。
var OriginalOutgoingHeaderDict = map[string]struct{}{
	HeaderSetCookie: {},
}

func OutgoingHeaderMatcher(key string) (string, bool) {
	if _, ok := OriginalOutgoingHeaderDict[key]; ok {
		return key, ok
	}
	return fmt.Sprintf("%s%s", runtime.MetadataHeaderPrefix, key), true
}
