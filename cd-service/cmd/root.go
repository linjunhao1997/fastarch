// Package cmd 是 cd-service 的进程入口：发布链路与容器/K8s 管控面（gRPC + gateway）。
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/linjunhao1997/contrib/pkg/obs"
	"github.com/spf13/cobra"
	mysqldrv "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"cd-service/conf"
	"cd-service/pkg/migrate"
	"cd-service/pkg/release"
	"cd-service/pkg/runner"
	"cd-service/pkg/runtime/docker"
	"cd-service/pkg/runtime/k8s"
	"cd-service/server"
)

var configPath string

// Execute 组装 cobra 命令树。默认（不带子命令）等价于 serve：一次拉起全部监听。
func Execute() {
	root := &cobra.Command{
		Use:           "cd-service",
		Short:         "持续交付平台：发布链路 + 容器/K8s 管控面",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			log.SetFlags(log.LstdFlags)
		},
	}
	root.PersistentFlags().StringVarP(&configPath, "config", "c", "conf/config.yaml", "配置文件路径")

	root.AddCommand(newServeCmd(), newGrpcCmd(), newHTTPCmd())

	root.RunE = func(cmd *cobra.Command, _ []string) error {
		return runServe(configPath)
	}

	if err := root.Execute(); err != nil {
		log.Fatalf("cd-service 退出：%v", err)
	}
}

func newServeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "同时启动管控面 gRPC(:9094) 与 gateway(:8085，含 Webhook 接收)",
		RunE: func(*cobra.Command, []string) error {
			return runServe(configPath)
		},
	}
}

func newGrpcCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "grpc",
		Short: "只启动管控面 gRPC 服务",
		RunE: func(*cobra.Command, []string) error {
			dep, err := bootstrap(configPath)
			if err != nil {
				return err
			}
			cp, err := buildControlPlane(dep)
			if err != nil {
				return err
			}
			defer closeDeps(dep)
			ctx, stop := signalContext()
			defer stop()
			defer setupTracing(ctx)()
			return server.RunControlGrpcServer(ctx, cp)
		},
	}
}

func newHTTPCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "http",
		Short: "只启动管控面 grpc-gateway（需 grpc 子命令已在运行）",
		RunE: func(*cobra.Command, []string) error {
			dep, err := bootstrap(configPath)
			if err != nil {
				return err
			}
			defer closeDeps(dep)
			rel, err := buildReleaseManager(dep, false)
			if err != nil {
				return err
			}
			cp := &server.ControlPlane{
				Config:  dep.cfg,
				DB:      dep.db,
				Release: rel,
			}
			ctx, stop := signalContext()
			defer stop()
			defer setupTracing(ctx)()
			return server.RunControlHttpServer(ctx, cp)
		},
	}
}

// deps 是进程级依赖：配置与数据库连接。
type deps struct {
	cfg *conf.Config
	db  *gorm.DB
}

func bootstrap(path string) (*deps, error) {
	// 先打一行启动日志：进程起不来时，日志里有这一行就说明配置之前已经走过，
	// 没有这一行就说明连配置都没读到，排查方向完全不同。
	log.Printf("INFO cd-service 启动：读取配置 %s", path)
	cfg, err := conf.Load(path)
	if err != nil {
		return nil, fmt.Errorf("加载配置失败：%w", err)
	}
	dsn := dsnWithTimeouts(cfg.Database.DSN)
	log.Printf("INFO cd-service 连接数据库 %s", redactDSN(dsn))
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("连接数据库失败：%w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接池失败：%w", err)
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(time.Hour)
	if err := migrate.Run(db); err != nil {
		return nil, fmt.Errorf("数据库迁移失败：%w", err)
	}
	return &deps{cfg: cfg, db: db}, nil
}

// dsnWithTimeouts 给 MySQL DSN 补上拨号与读写超时。
//
// go-sql-driver 默认不设超时：一旦 MySQL 不可达但 TCP 包被丢弃（宿主重启、
// docker 网络抖动、防火墙黑洞），连接会一直挂着，进程既不监听也不打日志，
// 健康检查一路红、Pod 里看不到任何线索。补上超时后会在几秒内失败并给出原因。
func dsnWithTimeouts(raw string) string {
	cfg, err := mysqldrv.ParseDSN(raw)
	if err != nil {
		return raw
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = 30 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 30 * time.Second
	}
	return cfg.FormatDSN()
}

// redactDSN 只保留 host/db 用于日志，口令一律不打印。
func redactDSN(dsn string) string {
	cfg, err := mysqldrv.ParseDSN(dsn)
	if err != nil {
		return "(无法解析的 DSN)"
	}
	return fmt.Sprintf("%s/%s", cfg.Addr, cfg.DBName)
}

func closeDeps(d *deps) {
	if d == nil || d.db == nil {
		return
	}
	if sqlDB, err := d.db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

// buildControlPlane 装配管控面依赖：Docker Engine 客户端与 K8s 集群注册表。
func buildControlPlane(d *deps) (*server.ControlPlane, error) {
	cfg := d.cfg
	if cfg.Control.DockerHost == "" {
		return nil, errors.New("control.docker_host 未配置")
	}
	dock, err := docker.New(cfg.Control.DockerHost)
	if err != nil {
		return nil, fmt.Errorf("初始化 Docker 客户端失败：%w", err)
	}
	clusters := make([]k8s.ClusterConfig, 0, len(cfg.Control.Clusters))
	for _, c := range cfg.Control.Clusters {
		clusters = append(clusters, k8s.ClusterConfig{
			Name: c.Name, Kubeconfig: c.Kubeconfig, Context: c.Context, Default: c.Default,
		})
	}
	if len(clusters) == 0 {
		return nil, errors.New("control.clusters 未配置任何集群")
	}
	rel, err := buildReleaseManager(d, true)
	if err != nil {
		return nil, err
	}
	return &server.ControlPlane{
		Config: cfg, DB: d.db, Docker: dock, Clusters: k8s.NewRegistry(clusters),
		Release: rel,
	}, nil
}

// buildReleaseManager 构造发布管理器。recover 仅由持有发布执行职责的进程开启
// （serve/grpc），避免网关进程重复把在途运行标记为失败。
//
// runtime.cli 决定执行载体：docker 走 Docker Engine HTTP API（镜像进 Docker
// 镜像库），其余值（wslc）走本地 CLI。
func buildReleaseManager(d *deps, recover bool) (*release.Manager, error) {
	workDir := d.cfg.Server.WorkDir
	timeout := time.Duration(d.cfg.Runtime.CommandTimeoutSeconds) * time.Second
	var r runner.Runner
	switch strings.ToLower(strings.TrimSpace(d.cfg.Runtime.CLI)) {
	case "docker", "k8s":
		if strings.TrimSpace(d.cfg.Control.DockerHost) == "" {
			return nil, fmt.Errorf("runtime.cli=%s 需要配置 control.docker_host", d.cfg.Runtime.CLI)
		}
		dc, err := docker.New(d.cfg.Control.DockerHost)
		if err != nil {
			return nil, fmt.Errorf("初始化 Docker 运行时失败：%w", err)
		}
		dockerRunner := runner.NewDockerRunner(dc, workDir, timeout)
		if strings.ToLower(strings.TrimSpace(d.cfg.Runtime.CLI)) == "docker" {
			r = dockerRunner
			break
		}
		// k8s：构建复用 Docker，再发布成 Deployment/Service/Ingress。
		clusters := make([]k8s.ClusterConfig, 0, len(d.cfg.Control.Clusters))
		for _, c := range d.cfg.Control.Clusters {
			clusters = append(clusters, k8s.ClusterConfig{
				Name: c.Name, Kubeconfig: c.Kubeconfig, Context: c.Context, Default: c.Default,
			})
		}
		if len(clusters) == 0 {
			return nil, errors.New("runtime.cli=k8s 需要配置 control.clusters")
		}
		registry := k8s.NewRegistry(clusters)
		kube, err := registry.Client(registry.DefaultName())
		if err != nil {
			return nil, fmt.Errorf("初始化 K8s 客户端失败：%w", err)
		}
		k8sRunner := runner.NewK8sRunner(dockerRunner, kube, workDir, timeout)
		k8sRunner.KindNode = d.cfg.Control.KindNode
		k8sRunner.WSLDistro = d.cfg.Control.WSLDistro
		k8sRunner.IngressPort = d.cfg.Control.IngressPort
		// 配了镜像仓库就由节点自己拉镜像，不再 ctr import 灌节点。
		k8sRunner.UseRegistry = d.cfg.Control.Registry.Enabled()
		k8sRunner.RegistryURL = d.cfg.Control.Registry.URL
		k8sRunner.RegistryUser = d.cfg.Control.Registry.Username
		k8sRunner.RegistryPassword = d.cfg.Control.Registry.Password
		r = k8sRunner
	default:
		r = runner.NewWSLCRunner(d.cfg.Runtime.CLI, workDir, timeout)
	}
	if recover {
		return release.NewManager(d.db, r, d.cfg), nil
	}
	return release.NewManagerQuiet(d.db, r, d.cfg), nil
}

// signalContext 返回随 SIGINT/SIGTERM 取消的 ctx。
func signalContext() (context.Context, func()) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	return ctx, stop
}

// setupTracing 初始化 OTel（W3C traceparent + OTLP 上报），返回冲刷并关闭的函数。
// 端点由 FASTARCH_OTEL_ENDPOINT 指定；未配置时只生成 span 不上报。
// 失败只告警，不影响发布链路启动。
func setupTracing(ctx context.Context) func() {
	shutdown, err := obs.Setup(ctx, obs.Options{
		ServiceName: "cd-service",
		Endpoint:    os.Getenv("FASTARCH_OTEL_ENDPOINT"),
	})
	if err != nil {
		log.Printf("WARN tracing disabled: %v", err)
		return func() {}
	}
	return func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdown(flushCtx)
	}
}

// runServe 同时启动两个监听：管控面 gRPC、管控面 gateway（含 Webhook 接收）。
func runServe(path string) error {
	d, err := bootstrap(path)
	if err != nil {
		return err
	}
	defer closeDeps(d)

	cp, err := buildControlPlane(d)
	if err != nil {
		return err
	}

	ctx, stop := signalContext()
	defer stop()
	defer setupTracing(ctx)()

	errCh := make(chan error, 2)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("grpc 管控面 panic：%v", r)
			}
		}()
		errCh <- server.RunControlGrpcServer(ctx, cp)
	}()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("gateway 管控面 panic：%v", r)
			}
		}()
		errCh <- server.RunControlHttpServer(ctx, cp)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Printf("INFO cd-service 收到退出信号，开始优雅停止")
		return nil
	}
}
