package server

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/linjunhao1997/contrib/pkg/authz"
	"github.com/linjunhao1997/contrib/pkg/database"
	"github.com/linjunhao1997/contrib/pkg/server/grpcserver"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"github.com/spf13/cast"
	"google.golang.org/grpc"
	"gorm.io/gorm"

	"sender-service/conf"
	"sender-service/pkg/dispatch"
	"sender-service/pkg/migration"
	"sender-service/pkg/service"
)

const errorDomain = "sender-service"

// RunGrpcServer 组装 sender-service 的 gRPC 服务：迁移、DB、判权客户端、
// 拦截器链、服务注册后阻塞运行，ctx 取消时优雅退出。
func RunGrpcServer(ctx context.Context, cfg *conf.Config) error {
	// broker 口令走 Secret 注入，这里把 sender.mq.url 里的占位符展开。
	if err := cfg.ExpandMQURL(); err != nil {
		return err
	}
	// 表创建与种子由内嵌迁移承担，失败 fail-fast。
	if err := migration.Run(cfg.Database.DSN); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	db, err := database.NewMySQL(cfg.Database.DSN)
	if err != nil {
		return fmt.Errorf("init database: %w", err)
	}

	appId := cfg.Sender.ApplicationId
	if appId <= 0 {
		return fmt.Errorf("sender.application_id must be positive")
	}
	if cfg.Sender.IamAddr == "" {
		return fmt.Errorf("sender.iam_addr is required for inbound authorization")
	}
	// 归属应用摘要（宿主固定值，来自配置；与 IAM 种子 000010 一致）。
	// 只读回填到模板/记录响应，避免为每条记录跨服务查应用目录。
	appSummary := &common_v1.ApplicationSummary{
		Id:     cast.ToString(appId),
		Code:   cfg.Sender.ApplicationCode,
		Name:   cfg.Sender.ApplicationName,
		Status: "enabled",
	}
	// 入站判权薄客户端：透传 JWT 调 IAM CheckPermission（ADR 0005）。
	// 统一登录后 sender 不再有登录端点，也不需要 IAM 服务账号 AK/SK。
	authzClient, err := authz.New(cfg.Sender.IamAddr)
	if err != nil {
		return fmt.Errorf("init authz client: %w", err)
	}
	defer func() { _ = authzClient.Close() }()

	authInterceptor := authz.Interceptor(authzClient, authz.Config{
		ApplicationId:   appId,
		AuthOnlyMethods: service.AuthOnlyMethods(),
		MethodPerms:     service.MethodPermsFor,
		ErrorDomain:     errorDomain,
		// ADR-0010 fail-closed：已认证非 admin 未带 x-fa-namespace-code 一律拒绝，
		// 不再回落默认命名空间。
		RequireDataNamespace: true,
	})

	srv, err := grpcserver.New(cfg.GRpc.AddrWithPort(),
		grpcserver.WithDefaultInterceptors(),
		grpcserver.WithErrorDomain(errorDomain),
		grpcserver.WithGormErrorMapping(),
		grpcserver.WithServerOptions(grpc.ChainUnaryInterceptor(authInterceptor)),
	)
	if err != nil {
		return fmt.Errorf("init grpc server: %w", err)
	}

	msgSvc, err := wireDelivery(ctx, cfg, db, appSummary)
	if err != nil {
		return err
	}
	if err := registerServices(srv.Grpc(), db, msgSvc, appId, appSummary); err != nil {
		return err
	}
	slog.Info("sender-service grpc ready", "addr", cfg.GRpc.AddrWithPort(), "application_id", appId,
		"queue", cfg.Sender.MQ.Enabled())
	return srv.Run(ctx)
}

// wireDelivery 组装投递链路：配了队列就接 RabbitMQ（publisher + worker + 补偿扫描），
// 没配就保持同步投递。队列连不上直接启动失败——配置说要用队列却静默降级，
// 结果就是「看起来发了、其实没发」，比启动失败更难查。
func wireDelivery(ctx context.Context, cfg *conf.Config, db *gorm.DB, appSummary *common_v1.ApplicationSummary) (*service.MessageService, error) {
	msgSvc := service.NewMessageService(db, cfg.Sender.ApplicationId, appSummary)
	if !cfg.Sender.MQ.Enabled() {
		slog.Info("sender delivery: sync mode (sender.mq.url 未配置)")
		return msgSvc, nil
	}
	client, err := dispatch.New(dispatch.Config{
		URL:      cfg.Sender.MQ.URL,
		Prefix:   cfg.Sender.MQ.Prefix,
		MaxRetry: cfg.Sender.MQ.MaxRetry,
		Prefetch: cfg.Sender.MQ.Prefetch,
	})
	if err != nil {
		return nil, fmt.Errorf("init delivery queue: %w", err)
	}
	msgSvc.UseQueue(client)
	worker := dispatch.NewConsumer(client, "sender-worker")
	go worker.Run(ctx, msgSvc)
	go worker.SweepLoop(ctx, msgSvc, queueSweepInterval)
	// 投递异常巡检：死信新增、队列积压、发送滞留都主动告警，别等有人盯着控制台。
	go msgSvc.WatchDelivery(ctx, service.AlertConfig{
		Enabled:             cfg.Sender.Alert.Enabled,
		Channel:             cfg.Sender.Alert.Channel,
		Recipient:           cfg.Sender.Alert.Recipient,
		Interval:            time.Duration(cfg.Sender.Alert.IntervalSeconds) * time.Second,
		Cooldown:            time.Duration(cfg.Sender.Alert.CooldownSeconds) * time.Second,
		QueueDepthThreshold: cfg.Sender.Alert.QueueDepthThreshold,
		PendingTimeout:      time.Duration(cfg.Sender.Alert.PendingTimeoutSeconds) * time.Second,
	})
	// 进程退出时关连接：AfterFunc 不用起 goroutine，也不会被 panic 带崩。
	context.AfterFunc(ctx, func() { _ = client.Close() })
	slog.Info("sender delivery: rabbitmq mode", "prefix", cfg.Sender.MQ.Prefix, "max_retry", client.MaxRetry())
	return msgSvc, nil
}

// queueSweepInterval 是补偿扫描周期：队列消息丢了最多 1 分钟内被重新排回。
const queueSweepInterval = time.Minute

// registerServices 注册消息/模板服务与 contrib 菜单/字典能力。
// contrib 实现的方法签名与 sender.v1 接口一致（require_unimplemented_servers=false），
// 可直接注册为 sender.v1 的服务（ADR 0003）。
func registerServices(s *grpc.Server, db *gorm.DB, msgSvc *service.MessageService, appId int64, appSummary *common_v1.ApplicationSummary) error {
	sender_v1.RegisterMessageServiceServer(s, msgSvc)
	sender_v1.RegisterTemplateServiceServer(s, service.NewTemplateService(db, appId, appSummary))
	sender_v1.RegisterChannelServiceServer(s, service.NewChannelService(db, appId, appSummary))

	menuSvc, err := service.NewMenuService(db, appId)
	if err != nil {
		return fmt.Errorf("build menu service: %w", err)
	}
	dictSvc, err := service.NewDictService(db, appId)
	if err != nil {
		return fmt.Errorf("build dict service: %w", err)
	}
	sender_v1.RegisterMenuServiceServer(s, menuSvc)
	sender_v1.RegisterDictServiceServer(s, dictSvc)
	return nil
}
