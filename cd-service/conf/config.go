package conf

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	databaseDSNEnv   = "DATABASE_DSN"
	mysqlPasswordEnv = "MYSQL_PASSWORD"
)

// expandEnvStrict 展开 DSN 占位符；变量缺失或为空时直接报错，
// 避免静默生成空口令连接串。与 contrib/pkg/config 的实现保持一致。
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

// Config 是 cd-service 的本地配置。密码不写默认值，缺失时启动失败。
type Config struct {
	Database DatabaseConfig `yaml:"database"`
	Server   ServerConfig   `yaml:"server"`
	Runtime  RuntimeConfig  `yaml:"runtime"`
	IAM      IAMConfig      `yaml:"iam"`
	GRpc     GRpcConfig     `yaml:"grpc"`
	Http     HttpConfig     `yaml:"http"`
	Control  ControlConfig  `yaml:"control"`
}

// GRpcConfig 是管控面 gRPC 服务监听配置（与既有 8084 控制台进程共存）。
type GRpcConfig struct {
	Addr string `yaml:"addr"`
	Port int    `yaml:"port"`
}

// AddrWithPort 返回 host:port 形式的监听地址。
func (c GRpcConfig) AddrWithPort() string {
	return fmt.Sprintf("%s:%d", c.Addr, c.Port)
}

// HttpConfig 是 grpc-gateway（REST）监听与上游 gRPC 地址。
type HttpConfig struct {
	Addr     string `yaml:"addr"`
	Port     int    `yaml:"port"`
	Endpoint string `yaml:"endpoint"`
}

// AddrWithPort 返回 host:port 形式的监听地址。
func (c HttpConfig) AddrWithPort() string {
	return fmt.Sprintf("%s:%d", c.Addr, c.Port)
}

// ControlConfig 是管控面接入配置：Docker Engine 地址、K8s 集群清单与 IAM 判权地址。
type ControlConfig struct {
	ApplicationID   int64           `yaml:"application_id"`
	ApplicationCode string          `yaml:"application_code"`
	ApplicationName string          `yaml:"application_name"`
	IAMAddr         string          `yaml:"iam_addr"`
	DockerHost      string          `yaml:"docker_host"`
	Clusters        []ClusterConfig `yaml:"clusters"`
}

// ClusterConfig 是一个 K8s 集群的接入配置；Kubeconfig 只在服务端使用，不下发前端。
type ClusterConfig struct {
	Name       string `yaml:"name"`
	Kubeconfig string `yaml:"kubeconfig"`
	Context    string `yaml:"context"`
	Default    bool   `yaml:"default"`
}

type DatabaseConfig struct {
	DSN string `yaml:"dsn"`
}

type ServerConfig struct {
	Addr     string `yaml:"addr"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	WorkDir  string `yaml:"work_dir"`
}

type RuntimeConfig struct {
	CLI                   string `yaml:"cli"`
	RegistryMirror        string `yaml:"registry_mirror"`
	ImagePrefix           string `yaml:"image_prefix"`
	BaseImage             string `yaml:"base_image"`
	CommandTimeoutSeconds int    `yaml:"command_timeout_seconds"`
}

// JWTSecretEnv 是 JWT 签名密钥的环境变量名，与 iam-service 共用同一密钥。
const JWTSecretEnv = "FA_JWT_SECRET"

// IAMConfig 是接入公司统一登录所需的配置。JWTSecret 与 IAM 共享。
type IAMConfig struct {
	Enabled           bool     `yaml:"enabled"`
	BaseURL           string   `yaml:"base_url"`
	AppCode           string   `yaml:"app_code"`
	AppID             int64    `yaml:"app_id"`
	JWTSecret         string   `yaml:"jwt_secret"`
	ApproverUsernames []string `yaml:"approver_usernames"`
	BasicFallback     bool     `yaml:"basic_fallback"`
	CookieSecure      bool     `yaml:"cookie_secure"`
	SessionCookie     string   `yaml:"session_cookie"`
	CSRFCookie        string   `yaml:"csrf_cookie"`
	// SSOCookie 是同主机 IAM 登录写入的 HttpOnly Cookie（当前为 authorization）。
	// 为空表示关闭 Cookie 单点进入；启用时只在 GET /?sso=1 做一次会话交换。
	SSOCookie string `yaml:"sso_cookie"`
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if dsn := os.Getenv(databaseDSNEnv); dsn != "" {
		c.Database.DSN = dsn
	} else if strings.Contains(c.Database.DSN, "${") {
		expanded, err := expandEnvStrict(c.Database.DSN)
		if err != nil {
			return nil, fmt.Errorf("database.dsn: %w", err)
		}
		c.Database.DSN = expanded
	}
	if pwd := os.Getenv("CD_PASSWORD"); pwd != "" {
		c.Server.Password = pwd
	}
	// Basic 后门与 Cookie Secure 可由环境变量覆盖；生产建议关闭 basic_fallback、开启 cookie_secure。
	if v := os.Getenv("CD_BASIC_FALLBACK"); v == "true" || v == "1" {
		c.IAM.BasicFallback = true
	} else if v == "false" || v == "0" {
		c.IAM.BasicFallback = false
	}
	if v := os.Getenv("CD_COOKIE_SECURE"); v == "true" || v == "1" {
		c.IAM.CookieSecure = true
	} else if v == "false" || v == "0" {
		c.IAM.CookieSecure = false
	}
	// JWT 密钥优先从环境变量注入，与 iam-service 共享同一签名密钥。
	if secret := os.Getenv(JWTSecretEnv); secret != "" {
		c.IAM.JWTSecret = secret
	}
	if c.Database.DSN == "" {
		return nil, fmt.Errorf("database.dsn is required")
	}
	if c.Server.Username == "" || c.Server.Password == "" {
		return nil, fmt.Errorf("server.username and server.password are required")
	}
	if c.Server.Addr == "" {
		c.Server.Addr = "127.0.0.1"
	}
	if c.Server.Port == 0 {
		c.Server.Port = 8084
	}
	if c.Server.WorkDir == "" {
		c.Server.WorkDir = "."
	}
	if c.Runtime.CLI == "" {
		c.Runtime.CLI = "wslc"
	}
	if c.Runtime.RegistryMirror == "" {
		c.Runtime.RegistryMirror = "docker.1ms.run"
	}
	if c.Runtime.ImagePrefix == "" {
		c.Runtime.ImagePrefix = "cicd"
	}
	if c.Runtime.CommandTimeoutSeconds <= 0 {
		c.Runtime.CommandTimeoutSeconds = 300
	}
	if c.IAM.Enabled {
		if c.IAM.BaseURL == "" || c.IAM.AppCode == "" || c.IAM.AppID <= 0 || c.IAM.JWTSecret == "" {
			return nil, fmt.Errorf("iam.base_url, iam.app_code, iam.app_id and iam.jwt_secret are required when iam.enabled")
		}
	}
	if c.IAM.SessionCookie == "" {
		c.IAM.SessionCookie = "cicd_session"
	}
	if c.IAM.CSRFCookie == "" {
		c.IAM.CSRFCookie = "cicd_csrf"
	}
	if c.GRpc.Addr == "" {
		c.GRpc.Addr = "127.0.0.1"
	}
	if c.GRpc.Port == 0 {
		c.GRpc.Port = 9094
	}
	if c.Http.Addr == "" {
		c.Http.Addr = "127.0.0.1"
	}
	if c.Http.Port == 0 {
		c.Http.Port = 8085
	}
	if c.Http.Endpoint == "" {
		c.Http.Endpoint = c.GRpc.AddrWithPort()
	}
	if c.Control.ApplicationID == 0 {
		c.Control.ApplicationID = 5
	}
	if c.Control.ApplicationCode == "" {
		c.Control.ApplicationCode = "cd"
	}
	if c.Control.ApplicationName == "" {
		c.Control.ApplicationName = "持续交付平台"
	}
	if c.Control.IAMAddr == "" {
		c.Control.IAMAddr = "127.0.0.1:9090"
	}
	return &c, nil
}
