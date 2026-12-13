package conf

import (
	"fmt"
	"os"
	"strconv"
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
	Source   SourceConfig   `yaml:"source"`
	GRpc     GRpcConfig     `yaml:"grpc"`
	Http     HttpConfig     `yaml:"http"`
	Control  ControlConfig  `yaml:"control"`
}

// GRpcConfig 是管控面 gRPC 服务监听配置。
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
	// 发布到 K8s 时用的统一入口：<流水线 code>.<ingress_domain>:<ingress_port>。
	IngressDomain string `yaml:"ingress_domain"`
	IngressPort   int    `yaml:"ingress_port"`
	// kind 节点容器名；非空时发布前把镜像 docker save | ctr import 灌进节点。
	KindNode string `yaml:"kind_node"`
	// WSL 发行版名，kind 节点在 WSL 的 Docker 里时需要。
	WSLDistro string `yaml:"wsl_distro"`
	// 服务自己跑在集群里时置 true：健康检查不再回环到宿主入口端口，
	// 而是直连 <工作负载>.<命名空间>.svc.cluster.local:<container_port>。
	VerifyInCluster bool `yaml:"verify_in_cluster"`
	// Registry 是镜像仓库配置；URL 为空时退回「构建好后灌进 kind 节点」的老路径。
	Registry RegistryConfig `yaml:"registry"`
	// Notify 是发布结果的外部通知；webhook 为空说明没开通知。
	Notify NotifyConfig `yaml:"notify"`
}

// NotifyConfig 是发布结果通知（目前对接飞书群自定义机器人）。
type NotifyConfig struct {
	// Webhook 是群机器人地址；留空时读环境变量 FEISHU_WEBHOOK。
	Webhook string `yaml:"webhook"`
	// Secret 是机器人「签名校验」的密钥；留空时读 FEISHU_SECRET。
	Secret string `yaml:"secret"`
	// ConsoleURL 是详情链接前缀，如 http://console.fastarch.local:18080；
	// 留空时按 ingress_domain / ingress_port 拼成 console.<domain>:<port>。
	ConsoleURL string `yaml:"console_url"`
	// OnSuccess 决定成功发布要不要也通知：空=只报失败（默认），
	// all=所有环境，其它值按环境 code 精确匹配（如 prod）。
	OnSuccess string `yaml:"on_success"`
	// SenderAddr 是消息中心 HTTP 入口；配了就优先走 sender（发送记录落在消息中心），
	// 留空则退回直连 webhook。
	SenderAddr string `yaml:"sender_addr"`
	// IAMAuthURL 是凭证登录地址，用 AK/SK 换 sender 判权所需的 token。
	IAMAuthURL string `yaml:"iam_auth_url"`
	// Channel 是发送渠道 code（消息中心「发送渠道」里配的那条），默认 feishu。
	Channel string `yaml:"channel"`
	// Namespace 是数据命名空间 code，默认 default。
	Namespace string `yaml:"namespace"`
	// AccessKey / SecretKey 是应用凭证；留空时读 SENDER_ACCESS_KEY / SENDER_SECRET_KEY。
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	// SenderRecipient 是通知接收对象（只做留痕，如「研发群」）。
	SenderRecipient string `yaml:"sender_recipient"`
}

// UseSender 表示通知走消息中心（而不是直连 webhook）。
func (n NotifyConfig) UseSender() bool {
	return strings.TrimSpace(n.SenderAddr) != "" &&
		strings.TrimSpace(n.IAMAuthURL) != "" &&
		strings.TrimSpace(n.AccessKey) != "" &&
		strings.TrimSpace(n.SecretKey) != ""
}

// Enabled 表示配了通知出口（直连 webhook 或消息中心任一）。
func (n NotifyConfig) Enabled() bool {
	return strings.TrimSpace(n.Webhook) != "" || n.UseSender()
}

// SuccessScoped 判断某个环境的「发布成功」要不要通知。
// 默认不通知：成功是常态，刷屏反而会让人忽略失败。
func (n NotifyConfig) SuccessScoped(envCode string) bool {
	switch strings.TrimSpace(n.OnSuccess) {
	case "":
		return false
	case "all":
		return true
	default:
		return strings.TrimSpace(n.OnSuccess) == strings.TrimSpace(envCode)
	}
}

// DetailURL 拼出某次运行的详情页地址；都没配时返回空串，消息里就不放链接。
func (n NotifyConfig) DetailURL(ingressDomain string, ingressPort int, runID int64) string {
	base := strings.TrimRight(strings.TrimSpace(n.ConsoleURL), "/")
	if base == "" {
		d := strings.TrimSpace(ingressDomain)
		if d == "" || ingressPort <= 0 {
			return ""
		}
		base = fmt.Sprintf("http://console.%s:%d", d, ingressPort)
	}
	return fmt.Sprintf("%s/cd/releases/%d", base, runID)
}

// RegistryConfig 是镜像仓库（Harbor 等）的推送与拉取配置。
type RegistryConfig struct {
	// URL 是仓库地址，如 172.17.0.1:5000；为空表示不启用仓库。
	URL string `yaml:"url"`
	// Project 是仓库里的项目名，镜像地址拼成 <url>/<project>/<repo>:<version>。
	Project string `yaml:"project"`
	// Username / Password 是推送凭据；留空时读环境变量 HARBOR_USER / HARBOR_PASSWORD。
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	// PullSecret 是发布出的工作负载拉取镜像用的 Secret 名，默认 harbor-pull。
	PullSecret string `yaml:"pull_secret"`
}

// Enabled 表示是否启用镜像仓库路径。
func (r RegistryConfig) Enabled() bool {
	return strings.TrimSpace(r.URL) != ""
}

// RepoRef 把流水线里的镜像名归一成 <url>/<project>/<repo>。
// 兼容老配置：airepo/fastarch 只取最后一段 fastarch。
func (r RegistryConfig) RepoRef(image string) string {
	repo := strings.TrimSpace(image)
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		repo = repo[i+1:]
	}
	project := strings.TrimSpace(r.Project)
	if project == "" {
		project = "fastarch"
	}
	url := strings.TrimRight(strings.TrimSpace(r.URL), "/")
	if repo == "" || url == "" {
		return ""
	}
	return url + "/" + project + "/" + repo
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
	// WorkDir 是源码 checkout 与构建缓存的根目录。
	WorkDir string `yaml:"work_dir"`
}

// SourceConfig 是 Git 源码获取与仓库查询配置；Token 留空时读环境变量 CD_GIT_TOKEN。
type SourceConfig struct {
	// Provider 决定仓库列表来源：github、gitea 或 generic（仅支持分支查询）。
	Provider string `yaml:"provider"`
	// APIBase 是 Git 托管平台 REST API 地址：GitHub Enterprise 填 https://host/api/v3，
	// 自建 Gitea 填 http://host:3000/api/v1。
	APIBase string `yaml:"api_base"`
	// APITimeoutSeconds 限制仓库/分支查询的远端请求时间。
	APITimeoutSeconds int    `yaml:"api_timeout_seconds"`
	GitBin            string `yaml:"git_bin"`
	Depth             int    `yaml:"depth"`
	Token             string `yaml:"token"`
	// CloneBase 是「服务端 clone 用」的仓库基地址（如 http://172.17.0.1:3000）。
	// 自建 Git 控制台常配成 127.0.0.1，浏览器能开但集群里的服务打不通；
	// 配置后仓库列表与 clone 都会把回环地址换成这个 host。留空表示不改写。
	CloneBase string `yaml:"clone_base"`
}

type RuntimeConfig struct {
	// CLI 是发布链路的执行载体：docker（Docker Engine API，镜像进 Docker 镜像库）
	// 或 wslc（本机 CLI，镜像进 wslc 私有存储）。
	CLI                   string `yaml:"cli"`
	RegistryMirror        string `yaml:"registry_mirror"`
	ImagePrefix           string `yaml:"image_prefix"`
	BaseImage             string `yaml:"base_image"`
	CommandTimeoutSeconds int    `yaml:"command_timeout_seconds"`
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
	if c.Database.DSN == "" {
		return nil, fmt.Errorf("database.dsn is required")
	}
	if c.Server.WorkDir == "" {
		c.Server.WorkDir = "."
	}
	if c.Runtime.CLI == "" {
		c.Runtime.CLI = "docker"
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
	if c.Source.Provider == "" {
		c.Source.Provider = "github"
	}
	if v := os.Getenv("CD_GIT_PROVIDER"); v != "" {
		c.Source.Provider = v
	}
	if c.Source.APIBase == "" {
		if strings.EqualFold(c.Source.Provider, "gitea") {
			c.Source.APIBase = "http://127.0.0.1:3000/api/v1"
		} else {
			c.Source.APIBase = "https://api.github.com"
		}
	}
	if v := os.Getenv("CD_GIT_API_BASE"); v != "" {
		c.Source.APIBase = v
	}
	if c.Source.APITimeoutSeconds <= 0 {
		c.Source.APITimeoutSeconds = 20
	}
	if c.Source.GitBin == "" {
		c.Source.GitBin = "git"
	}
	if c.Source.Depth <= 0 {
		c.Source.Depth = 1
	}
	if c.Source.Token == "" {
		c.Source.Token = os.Getenv("CD_GIT_TOKEN")
	}
	if c.GRpc.Addr == "" {
		c.GRpc.Addr = "127.0.0.1"
	}
	if c.GRpc.Port == 0 {
		c.GRpc.Port = 9094
	}
	// Windows 的动态端口范围默认是 1024–15000，Hyper-V/WSL 会从里面租走整段端口
	// （例如 8051–8150），8085 可能 bind 失败。用 CD_HTTP_PORT 换到 15000 以上。
	if v := os.Getenv("CD_HTTP_ADDR"); v != "" {
		c.Http.Addr = v
	}
	if v := os.Getenv("CD_HTTP_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 && p < 65536 {
			c.Http.Port = p
		}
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
	if c.Control.Registry.Username == "" {
		c.Control.Registry.Username = os.Getenv("HARBOR_USER")
	}
	if c.Control.Registry.Password == "" {
		c.Control.Registry.Password = os.Getenv("HARBOR_PASSWORD")
	}
	if c.Control.Registry.Project == "" {
		c.Control.Registry.Project = "fastarch"
	}
	if c.Control.Registry.PullSecret == "" {
		c.Control.Registry.PullSecret = "harbor-pull"
	}
	if c.Control.Registry.Enabled() && (c.Control.Registry.Username == "" || c.Control.Registry.Password == "") {
		return nil, fmt.Errorf("control.registry.url 已配置，但缺少推送凭据（control.registry.username/password 或 HARBOR_USER/HARBOR_PASSWORD）")
	}
	if c.Control.Notify.Webhook == "" {
		c.Control.Notify.Webhook = os.Getenv("FEISHU_WEBHOOK")
	}
	if c.Control.Notify.Secret == "" {
		c.Control.Notify.Secret = os.Getenv("FEISHU_SECRET")
	}
	if c.Control.Notify.AccessKey == "" {
		c.Control.Notify.AccessKey = os.Getenv("SENDER_ACCESS_KEY")
	}
	if c.Control.Notify.SecretKey == "" {
		c.Control.Notify.SecretKey = os.Getenv("SENDER_SECRET_KEY")
	}
	if c.Control.Notify.Channel == "" {
		c.Control.Notify.Channel = "feishu"
	}
	if c.Control.Notify.Namespace == "" {
		c.Control.Notify.Namespace = "default"
	}
	if c.Control.Notify.SenderRecipient == "" {
		c.Control.Notify.SenderRecipient = "研发群"
	}
	return &c, nil
}
