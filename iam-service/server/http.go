package server

import (
	"context"
	"fmt"

	"github.com/linjunhao1997/contrib/pkg/server/httpserver"
	iam_v1 "github.com/linjunhao1997/idl/pb/iam"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"iam-service/conf"
)

// RunHttpServer 组装 grpc-gateway 反向代理并阻塞运行，ctx 取消时优雅退出。
// 注意：gateway 只负责协议转换，业务服务由 grpc 子命令提供，需先启动 gRPC 服务。
func RunHttpServer(ctx context.Context, cfg *conf.Config) error {
	dialOptions := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultServiceConfig(`{"loadBalancingPolicy": "round_robin"}`),
		// 关键：网关到业务服务的这一跳用 OTel 客户端 span 把 traceparent 注入 metadata，
		// 否则服务端只能自己新起一条 trace，浏览器拿到的 trace-id 就对不上服务端日志。
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	}

	mux := httpserver.NewMux()

	if err := iam_v1.RegisterAccountServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register account service handler: %w", err)
	}
	if err := iam_v1.RegisterAuthenticationServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register authentication service handler: %w", err)
	}
	if err := iam_v1.RegisterAuthorizationServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register authorization service handler: %w", err)
	}
	if err := iam_v1.RegisterApplicationServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register application service handler: %w", err)
	}
	if err := iam_v1.RegisterAccessCredentialServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register access credential service handler: %w", err)
	}
	if err := iam_v1.RegisterMenuServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register menu service handler: %w", err)
	}
	if err := iam_v1.RegisterDictServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register dict service handler: %w", err)
	}
	// 命名空间：控制台的数据范围选择器与账号命名空间绑定都走这组接口，
	// 早期漏注册会让 /namespace/namespaces 落到前端 SPA 回退（返回 index.html）。
	if err := iam_v1.RegisterNamespaceServiceHandlerFromEndpoint(ctx, mux, cfg.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register namespace service handler: %w", err)
	}

	// 网关是 trace 起点：统一生成/沿用 W3C traceparent，并在响应头回写。
	return httpserver.Run(ctx, cfg.Http.AddrWithPort(), httpserver.TraceMiddleware("iam-gateway")(mux))
}
