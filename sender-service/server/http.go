package server

import (
	"context"
	"fmt"

	"github.com/linjunhao1997/contrib/pkg/server/httpserver"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"sender-service/conf"
)

// RunHttpServer 组装 grpc-gateway 反向代理；业务服务由 grpc 子命令提供，需先启动。
func RunHttpServer(ctx context.Context, cfg *conf.Config) error {
	dialOptions := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultServiceConfig(`{"loadBalancingPolicy": "round_robin"}`),
		// 网关到服务的这一跳把 traceparent 注入 metadata，保证同一条 trace。
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	}
	mux := httpserver.NewMux()

	// 统一登录：sender 不再暴露登录端点，JWT 由 IAM 签发、入站拦截层透传判权。
	if err := sender_v1.RegisterMessageServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register message service handler: %w", err)
	}
	if err := sender_v1.RegisterTemplateServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register template service handler: %w", err)
	}
	if err := sender_v1.RegisterChannelServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register channel service handler: %w", err)
	}
	if err := sender_v1.RegisterMenuServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register menu service handler: %w", err)
	}
	if err := sender_v1.RegisterDictServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register dict service handler: %w", err)
	}

	// 网关是 trace 起点：统一生成/沿用 W3C traceparent，并在响应头回写。
	return httpserver.Run(ctx, cfg.Http.AddrWithPort(), httpserver.TraceMiddleware("sender-gateway")(mux))
}
