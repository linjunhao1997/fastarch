package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"cd-service/conf"
	"cd-service/pkg/migrate"
	"cd-service/pkg/release"
	"cd-service/pkg/runner"
	"cd-service/server"
)

func main() {
	configPath := flag.String("c", "conf/config.yaml", "配置文件路径")
	flag.Parse()

	log.SetFlags(log.LstdFlags)
	cfg, err := conf.Load(*configPath)
	if err != nil {
		log.Fatalf("加载配置失败：%v", err)
	}

	db, err := gorm.Open(mysql.Open(cfg.Database.DSN), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		log.Fatalf("连接数据库失败：%v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("获取数据库连接池失败：%v", err)
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if err := migrate.Run(db); err != nil {
		log.Fatalf("数据库迁移失败：%v", err)
	}

	r := runner.NewWSLCRunner(cfg.Runtime.CLI, cfg.Server.WorkDir,
		time.Duration(cfg.Runtime.CommandTimeoutSeconds)*time.Second)
	mgr := release.NewManager(db, r, cfg)

	srv, err := server.New(cfg, mgr)
	if err != nil {
		log.Fatalf("初始化 HTTP 服务失败：%v", err)
	}
	httpServer := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", cfg.Server.Addr, cfg.Server.Port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("INFO cd-service listening addr=%s:%d", cfg.Server.Addr, cfg.Server.Port)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP 服务退出：%v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	log.Printf("INFO cd-service stopped")
}
