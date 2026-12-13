package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/linjunhao1997/contrib/pkg/authz"
	"github.com/linjunhao1997/contrib/pkg/server/grpcserver"
	"github.com/linjunhao1997/contrib/pkg/server/httpserver"
	cd_v1 "github.com/linjunhao1997/idl/pb/cd"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	"cd-service/conf"
	"cd-service/pkg/control"
	"cd-service/pkg/gitprovider"
	"cd-service/pkg/release"
	"cd-service/pkg/runtime/docker"
	"cd-service/pkg/runtime/k8s"
)

const controlErrorDomain = "cd-service"

// ControlPlane 是管控面依赖的运行时句柄集合，由 main 统一装配后注入 grpc/http 两个进程。
type ControlPlane struct {
	Config   *conf.Config
	DB       *gorm.DB
	Docker   *docker.Client
	Clusters *k8s.Registry
	Release  *release.Manager
}

// RunControlGrpcServer 组装管控面 gRPC 服务：默认拦截器链 + IAM 判权（unary）：
// 迁移由调用方先行完成，这里只注册服务并阻塞运行。
func RunControlGrpcServer(ctx context.Context, cp *ControlPlane) error {
	authzClient, err := authz.New(cp.Config.Control.IAMAddr)
	if err != nil {
		return fmt.Errorf("init authz client: %w", err)
	}
	defer func() { _ = authzClient.Close() }()

	authCfg := authz.Config{
		ApplicationId:   cp.Config.Control.ApplicationID,
		AuthOnlyMethods: control.AuthOnlyMethods(),
		MethodPerms:     control.MethodPermsFor,
		ErrorDomain:     controlErrorDomain,
	}
	srv, err := grpcserver.New(cp.Config.GRpc.AddrWithPort(),
		grpcserver.WithDefaultInterceptors(),
		grpcserver.WithErrorDomain(controlErrorDomain),
		grpcserver.WithServerOptions(
			grpc.ChainUnaryInterceptor(authz.Interceptor(authzClient, authCfg)),
			grpc.ChainStreamInterceptor(streamAuthInterceptor(authzClient, authCfg)),
		),
	)
	if err != nil {
		return fmt.Errorf("init control grpc server: %w", err)
	}

	appID := cp.Config.Control.ApplicationID
	cd_v1.RegisterContainerServiceServer(srv.Grpc(), control.NewContainerService(cp.Docker, cp.Config.Server.WorkDir))
	cd_v1.RegisterClusterServiceServer(srv.Grpc(), control.NewClusterService(cp.Clusters, control.NewWorkloadSpecStore(cp.DB)))
	if cp.Release != nil {
		gitSvc := gitprovider.NewService(
			cp.Config.Source.Provider,
			cp.Config.Source.APIBase,
			cp.Config.Source.Token,
			cp.Config.Source.GitBin,
			time.Duration(cp.Config.Source.APITimeoutSeconds)*time.Second,
		)
		cd_v1.RegisterReleaseServiceServer(srv.Grpc(), control.NewReleaseService(cp.Release, cp.DB, gitSvc))
	}

	menuSvc, err := control.NewMenuService(cp.DB, appID)
	if err != nil {
		return fmt.Errorf("build cd menu service: %w", err)
	}
	dictSvc, err := control.NewDictService(cp.DB, appID)
	if err != nil {
		return fmt.Errorf("build cd dict service: %w", err)
	}
	cd_v1.RegisterMenuServiceServer(srv.Grpc(), menuSvc)
	cd_v1.RegisterDictServiceServer(srv.Grpc(), dictSvc)

	slog.Info("cd control grpc ready", "addr", cp.Config.GRpc.AddrWithPort(), "application_id", appID)
	return srv.Run(ctx)
}

// streamAuthInterceptor 给服务端流式 RPC（日志跟随）补判权：authz 包只提供 unary
// 拦截器，流式方法若不单独判权会绕过 IAM（fail-closed 必须覆盖全部方法）。
func streamAuthInterceptor(client *authz.Client, cfg authz.Config) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if _, ok := cfg.AuthOnlyMethods[info.FullMethod]; ok {
			return handler(srv, ss)
		}
		required := cfg.MethodPerms(info.FullMethod)
		if len(required) == 0 {
			slog.Warn("permission denied: stream method not registered",
				"domain", cfg.ErrorDomain, "method", info.FullMethod)
			return status.Error(codes.PermissionDenied, "permission denied")
		}
		ok, _, _, err := client.CheckPermission(ss.Context(), required[0])
		if err != nil {
			slog.Error("iam check permission failed (fail-closed)",
				"domain", cfg.ErrorDomain, "method", info.FullMethod, "error", err)
			switch status.Code(err) {
			case codes.Unauthenticated:
				return status.Error(codes.Unauthenticated, "未登录或登录已过期")
			case codes.PermissionDenied:
				return status.Error(codes.PermissionDenied, "permission denied")
			default:
				return status.Error(codes.FailedPrecondition, "权限校验服务暂时不可用，请稍后重试")
			}
		}
		if !ok {
			return status.Error(codes.PermissionDenied, "permission denied")
		}
		return handler(srv, ss)
	}
}

// RunControlHttpServer 组装管控面 grpc-gateway（REST），业务由 grpc 进程提供，需先启动。
func RunControlHttpServer(ctx context.Context, cp *ControlPlane) error {
	dialOptions := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultServiceConfig(`{"loadBalancingPolicy": "round_robin"}`),
		// 网关到服务的这一跳把 traceparent 注入 metadata，保证同一条 trace。
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	}
	mux := httpserver.NewMux()

	if err := cd_v1.RegisterContainerServiceHandlerFromEndpoint(ctx, mux, cp.Config.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register container handler: %w", err)
	}
	if err := cd_v1.RegisterClusterServiceHandlerFromEndpoint(ctx, mux, cp.Config.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register cluster handler: %w", err)
	}
	if err := cd_v1.RegisterMenuServiceHandlerFromEndpoint(ctx, mux, cp.Config.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register menu handler: %w", err)
	}
	if err := cd_v1.RegisterDictServiceHandlerFromEndpoint(ctx, mux, cp.Config.Http.Endpoint, dialOptions); err != nil {
		return fmt.Errorf("register dict handler: %w", err)
	}
	if cp.Release != nil {
		if err := cd_v1.RegisterReleaseServiceHandlerFromEndpoint(ctx, mux, cp.Config.Http.Endpoint, dialOptions); err != nil {
			return fmt.Errorf("register release handler: %w", err)
		}
	}

	// 原生 HTTP 路由与网关共用监听：Git Webhook（原 8084 接收端）与健康检查。
	root := http.NewServeMux()
	root.Handle("/", mux)
	root.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	if cp.Release != nil {
		root.Handle("/api/webhooks/git/", NewWebhookHandler(cp.Release))
	}

	return httpserver.Run(ctx, cp.Config.Http.AddrWithPort(), httpserver.TraceMiddleware("cd-gateway")(root))
}
