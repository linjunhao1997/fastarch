// Package config 提供服务通用的配置段定义和基于 viper 的泛型配置加载器。
//
// 每个服务定义自己的 Config 结构体，按需嵌入本包提供的通用配置段：
//
//	type Config struct {
//	    App      config.App      `mapstructure:"app"`
//	    GRpc     config.GRpc     `mapstructure:"grpc"`
//	    Http     config.Http     `mapstructure:"http"`
//	    Database config.Database `mapstructure:"database"`
//	    Redis    config.Redis    `mapstructure:"redis"`
//	    // ...服务自己的配置段
//	}
//
// 然后调用 Load[Config] 加载即可。
package config

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/linjunhao1997/contrib/pkg/database"
	"github.com/spf13/viper"
)

// App 服务自身信息。
type App struct {
	Name string `mapstructure:"name"`
	Mode string `mapstructure:"mode"` // debug / release
}

// GRpc gRPC 服务监听配置。
type GRpc struct {
	Addr string `mapstructure:"addr"`
	Port int    `mapstructure:"port"`
}

// AddrWithPort 返回 host:port 形式的监听地址。
func (c GRpc) AddrWithPort() string {
	return fmt.Sprintf("%s:%d", c.Addr, c.Port)
}

// Http HTTP（grpc-gateway）监听与上游配置。
type Http struct {
	Addr     string `mapstructure:"addr"`
	Port     int    `mapstructure:"port"`
	Endpoint string `mapstructure:"endpoint"` // 反向代理的 gRPC 地址
}

// AddrWithPort 返回 host:port 形式的监听地址。
func (c Http) AddrWithPort() string {
	return fmt.Sprintf("%s:%d", c.Addr, c.Port)
}

// Database 数据库连接配置。
type Database struct {
	DSN string `mapstructure:"dsn"`
}

// Redis Redis 连接配置。
type Redis struct {
	Addr string `mapstructure:"addr"`
}

// Jwt JWT 签发配置。
type Jwt struct {
	Secret          string `mapstructure:"secret"`
	ExpirationHours int    `mapstructure:"expiration_hours"`
}

type options struct {
	defaults    map[string]any
	searchPaths []string
}

// Option 配置加载选项。
type Option func(*options)

// WithDefaults 设置 viper 默认值（yaml 中缺省时生效），key 为点分路径，如 "grpc.port"。
func WithDefaults(defaults map[string]any) Option {
	return func(o *options) {
		o.defaults = defaults
	}
}

// WithSearchPaths 增加额外的配置文件兜底查找路径。
func WithSearchPaths(paths ...string) Option {
	return func(o *options) {
		o.searchPaths = append(o.searchPaths, paths...)
	}
}

// DatabaseDSNEnv 是数据库连接串的环境变量名，覆盖所有服务的 database.dsn。
// 生产环境必须通过环境变量注入，禁止在 config.yaml 中入库明文口令。
const DatabaseDSNEnv = "DATABASE_DSN"

// MySQLPasswordEnv 是 DSN 模板中 ${MYSQL_PASSWORD} 占位符的环境变量名。
const MySQLPasswordEnv = "MYSQL_PASSWORD"

// expandEnvStrict 展开字符串中的 ${VAR} / $VAR 占位符。
// 与 os.ExpandEnv 不同：任一变量缺失或为空时直接报错，避免静默生成
// 形如 "root:@tcp(...)" 的空口令 DSN 后在 GORM 连接阶段才暴露含糊错误。
func expandEnvStrict(s string) (string, error) {
	var missing []string
	expanded := os.Expand(s, func(key string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		missing = append(missing, key)
		return ""
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("unset environment variable(s): %s", strings.Join(missing, ", "))
	}
	return expanded, nil
}

// Load 从 path 读取 yaml 配置并反序列化到 T。
//
// 路径解析按以下顺序取第一个存在的文件（都不存在时仍使用 path，由 viper 报错）：
//  1. path：-c 显式传入，或工作目录恰好在服务目录时的 conf/config.yaml
//  2. <serviceName>/conf/config.yaml：在 monorepo 根目录启动（如 IDE 默认工作目录）
//  3. WithSearchPaths 指定的额外路径
//  4. 可执行文件同目录的 conf/config.yaml：部署时二进制旁放置配置
//
// 敏感项（DATABASE_DSN）优先从环境变量注入，覆盖 yaml 中的值。
func Load[T any](serviceName, path string, opts ...Option) (*T, error) {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	v := viper.New()
	v.SetConfigType("yaml")
	v.SetConfigFile(resolvePath(serviceName, path, o.searchPaths))
	// 不能开 AutomaticEnv：它会把配置键名和同名环境变量混在一起。
	// 典型案例是容器的 HOME=/root —— 顶层键 home（home-service 的业务段）
	// 会被解析成字符串 "/root"，整段结构体反序列化失败退化成零值，
	// 表现为 "home.application_id must be positive"。需要环境变量覆盖的项
	// （DATABASE_DSN、${MYSQL_PASSWORD}）在下面显式读取，不依赖 AutomaticEnv。
	for key, val := range o.defaults {
		v.SetDefault(key, val)
	}

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	// Unmarshal 不读取 AutomaticEnv，敏感项需显式 Set。
	// DATABASE_DSN 完整覆盖优先；否则展开 DSN 中的 ${VAR} 占位符。
	if dsn := os.Getenv(DatabaseDSNEnv); dsn != "" {
		v.Set("database.dsn", dsn)
	} else if raw := v.GetString("database.dsn"); strings.Contains(raw, "${") {
		expanded, err := expandEnvStrict(raw)
		if err != nil {
			return nil, fmt.Errorf("database.dsn: %w", err)
		}
		v.Set("database.dsn", expanded)
	}

	// DSN 超时统一在这里补，而不是散在各个连接点：
	// 服务的启动路径通常是「先跑 golang-migrate 迁移、再建 gorm 连接」，
	// 两处各拿一份 DSN。补在连接点会漏掉迁移那条路——迁移仍会无超时拨号，
	// MySQL 黑洞时进程卡在迁移里，表现和没修一样。
	if dsn := v.GetString("database.dsn"); dsn != "" {
		dsn = database.NormalizeDSN(dsn)
		v.Set("database.dsn", dsn)
		log.Printf("INFO 数据库 %s（拨号超时 %s）", database.RedactDSN(dsn), database.DefaultConnectTimeout)
	}

	cfg := new(T)
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	return cfg, nil
}

func resolvePath(serviceName, path string, extra []string) string {
	candidates := []string{path, filepath.Join(serviceName, "conf", "config.yaml")}
	candidates = append(candidates, extra...)
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "conf", "config.yaml"))
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	return path
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
