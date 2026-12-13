// Package obs 统一初始化 OpenTelemetry tracing：
// OTLP/HTTP 上报 + W3C TraceContext 传播器 + 采样策略。
//
// 约定：所有服务启动时调用一次 Setup；未配置 Endpoint 时仍初始化 SDK（span 生成本地丢弃），
// 保证 trace 头与日志字段始终存在，不因“没接 Jaeger”退化成无 trace。
package obs

import (
	"context"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Options 是 tracing 初始化参数。
type Options struct {
	// ServiceName 出现在 Jaeger 的服务下拉里（resource 属性 service.name）。
	ServiceName string
	// Endpoint 是 OTLP/HTTP 地址（如 172.17.0.1:4318）；空表示只生成不导出。
	Endpoint string
	// SampleRatio 采样比例，<=0 或 >=1 表示全采样。
	SampleRatio float64
}

// Setup 初始化全局 TracerProvider 与 propagator，返回关闭函数（进程退出前调用以冲刷批次）。
func Setup(ctx context.Context, opt Options) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	sampler := sdktrace.ParentBased(sdktrace.TraceIDRatioBased(1.0))
	if opt.SampleRatio > 0 && opt.SampleRatio < 1 {
		sampler = sdktrace.ParentBased(sdktrace.TraceIDRatioBased(opt.SampleRatio))
	}
	name := strings.TrimSpace(opt.ServiceName)
	if name == "" {
		name = "unknown-service"
	}

	providerOpts := []sdktrace.TracerProviderOption{
		sdktrace.WithSampler(sampler),
		sdktrace.WithResource(resource.NewWithAttributes("", attribute.String("service.name", name))),
	}
	if ep := strings.TrimSpace(opt.Endpoint); ep != "" {
		exp, err := otlptracehttp.New(ctx,
			otlptracehttp.WithEndpoint(ep),
			otlptracehttp.WithInsecure(),
			otlptracehttp.WithTimeout(3*time.Second),
		)
		if err != nil {
			return nil, err
		}
		providerOpts = append(providerOpts, sdktrace.WithBatcher(exp, sdktrace.WithBatchTimeout(2*time.Second)))
	}

	tp := sdktrace.NewTracerProvider(providerOpts...)
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}
