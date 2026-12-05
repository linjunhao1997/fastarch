// Package cmd 是 cd-service 的进程入口：控制台 REST（既有）、管控面 gRPC 与 gateway。
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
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
		Short:         "持续交付平台：发布控制台 + 容器/K8s 管控面",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			log.SetFlags(log.LstdFlags)
		},
	}
	root.PersistentFlags().StringVarP(&configPath, "config", "c", "conf/config.yaml", "配置文件路径")

	root.AddCommand(newServeCmd(), newWebCmd(), newGrpcCmd(), newHTTPCmd())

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
		Short: "同时启动控制台 REST(:8084)、管控面 gRPC(:9094) 与 gateway(:8085)",
		RunE: func(*cobra.Command, []string) error {
			return runServe(configPath)
		},
	}
}

func newWebCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "web",
		Short: "只启动既有发布控制台（REST + 内嵌页面）",
		RunE: func(*cobra.Command, []string) error {
			d, err := bootstrap(configPath)
			if err != nil {
				return err
			}
			defer closeDeps(d)
			httpServer, err := runWeb(d)
			if err != nil {
				return err
			}
			ctx, stop := signalContext()
			defer stop()
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return httpServer.Shutdown(shutdownCtx)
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
			ctx, stop := signalContext()
			defer stop()
			return server.RunControlHttpServer(ctx, &server.ControlPlane{Config: dep.cfg, DB: dep.db})
		},
	}
}

// deps 是进程级依赖：配置与数据库连接。
type deps struct {
	cfg *conf.Config
	db  *gorm.DB
}

func bootstrap(path string) (*deps, error) {
	cfg, err := conf.Load(path)
	if err != nil {
		return nil, fmt.Errorf("加载配置失败：%w", err)
	}
	db, err := gorm.Open(mysql.Open(cfg.Database.DSN), &gorm.Config{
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
	return &server.ControlPlane{
		Config: cfg, DB: d.db, Docker: dock, Clusters: k8s.NewRegistry(clusters),
	}, nil
}

// signalContext 返回随 SIGINT/SIGTERM 取消的 ctx。
func signalContext() (context.Context, func()) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	return ctx, stop
}

// runServe 同时启动三个监听：既有控制台、管控面 gRPC、管控面 gateway。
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

	httpServer, err := runWeb(d)
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	ctx, stop := signalContext()
	defer stop()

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

// runWeb 启动既有发布控制台；依赖（配置与 DB）由调用方持有并负责关闭。
func runWeb(d *deps) (*http.Server, error) {
	r := runner.NewWSLCRunner(d.cfg.Runtime.CLI, d.cfg.Server.WorkDir,
		time.Duration(d.cfg.Runtime.CommandTimeoutSeconds)*time.Second)
	mgr := release.NewManager(d.db, r, d.cfg)
	srv, err := server.New(d.cfg, mgr)
	if err != nil {
		return nil, fmt.Errorf("初始化 HTTP 服务失败：%w", err)
	}
	httpServer := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", d.cfg.Server.Addr, d.cfg.Server.Port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("ERROR web 服务 panic：%v", r)
			}
		}()
		log.Printf("INFO cd-service web listening addr=%s:%d", d.cfg.Server.Addr, d.cfg.Server.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("ERROR web 服务退出：%v", err)
		}
	}()
	return httpServer, nil
}
