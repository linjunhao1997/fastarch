package grpclib

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestParseTraceParent(t *testing.T) {
	traceID, spanID, flags, ok := parseTraceParent([]string{"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"})
	if !ok || traceID != "4bf92f3577b34da6a3ce929d0e0e4736" || spanID != "00f067aa0ba902b7" || flags != "01" {
		t.Fatalf("parse ok=%v trace=%q span=%q flags=%q", ok, traceID, spanID, flags)
	}

	invalid := []string{
		"",
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01",
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"00-4bf92f3577b34da6a3ce929d0e0e473-00f067aa0ba902b7-01",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7",
	}
	for _, v := range invalid {
		if _, _, _, ok := parseTraceParent([]string{v}); ok {
			t.Errorf("parseTraceParent(%q) should be invalid", v)
		}
	}
	if _, _, _, ok := parseTraceParent(nil); ok {
		t.Error("empty metadata should be invalid")
	}
}

// 没有任何上游 traceparent 时，拦截器要生成合规值并让 TraceIDFromContext 可读。
func TestTraceIDInterceptorGenerates(t *testing.T) {
	var got string
	_, err := TraceIDInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, _ interface{}) (interface{}, error) {
		got = TraceIDFromContext(ctx)
		return nil, nil
	})
	if err != nil {
		t.Fatalf("interceptor error: %v", err)
	}
	if len(got) != 32 || !isLowerHex(got) || isAllZero(got) {
		t.Fatalf("generated trace-id invalid: %q", got)
	}
}

// 上游带了 traceparent，就必须沿用它（服务端是新起 span 还是 noop 都不改变 trace-id）。
func TestTraceIDInterceptorKeepsUpstream(t *testing.T) {
	const upstream = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(TraceParent, upstream))

	var got string
	_, err := TraceIDInterceptor(ctx, nil, &grpc.UnaryServerInfo{}, func(c context.Context, _ interface{}) (interface{}, error) {
		got = TraceIDFromContext(c)
		return nil, nil
	})
	if err != nil {
		t.Fatalf("interceptor error: %v", err)
	}
	if got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("trace-id not inherited: %q", got)
	}

	if v := TraceIDFromMetadata(metadata.Pairs(TraceParent, upstream)); v != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("TraceIDFromMetadata=%q", v)
	}
	if v := TraceIDFromMetadata(metadata.Pairs(TraceParent, "bad")); v != "" {
		t.Fatalf("invalid metadata should yield empty, got %q", v)
	}
}

// randHex 必须只产出定长小写 hex，且两次不重复。
func TestRandomHex(t *testing.T) {
	a, b := randomHex(32), randomHex(32)
	if len(a) != 32 || len(b) != 32 || !isLowerHex(a) || !isLowerHex(b) {
		t.Fatalf("randHex invalid: %q %q", a, b)
	}
	if a == b {
		t.Fatal("randHex produced identical values")
	}
	if strings.ContainsAny(a, "ABCDEF") {
		t.Fatalf("randHex not lowercase: %q", a)
	}
}
