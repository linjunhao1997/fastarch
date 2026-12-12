// Package docker 是 Docker Engine HTTP API 的轻量原生客户端。
//
// 只依赖 net/http 与 encoding/json，不引入 moby 客户端，避免把整棵依赖树拖进
// cd-service。支持 tcp:// 与 http(s):// 形式的 Engine 地址（WSL2 下把 dockerd
// 暴露在 127.0.0.1:2375）；unix socket 仅适用于 Linux 部署，Windows 进程不解析。
package docker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNotFound 表示目标容器/镜像不存在，供服务层映射成 404。
var ErrNotFound = errors.New("docker: not found")

// Client 是 Docker Engine API 客户端。
type Client struct {
	base string
	http *http.Client
}

// New 按 host 构造客户端。支持 tcp://host:port、http(s)://host:port 与
// unix:///path/to/docker.sock（Pod 里挂宿主 socket 时用）。
func New(host string) (*Client, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, fmt.Errorf("docker host is required")
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if strings.HasPrefix(host, "unix://") {
		sock := strings.TrimPrefix(host, "unix://")
		if sock == "" {
			return nil, fmt.Errorf("invalid docker host %q: empty socket path", host)
		}
		transport := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", sock)
			},
		}
		// unix socket 场景下 Host 只是占位，真实地址由 DialContext 决定。
		return &Client{base: "http://docker", http: &http.Client{Transport: transport}}, nil
	}
	base := host
	switch {
	case strings.HasPrefix(host, "tcp://"):
		base = "http://" + strings.TrimPrefix(host, "tcp://")
	case strings.HasPrefix(host, "http://"), strings.HasPrefix(host, "https://"):
		base = host
	default:
		return nil, fmt.Errorf("unsupported docker host %q: use tcp://host:port or unix:///path", host)
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid docker host %q: %w", host, err)
	}
	transport := &http.Transport{
		DialContext: dialer.DialContext,
	}
	return &Client{
		base: strings.TrimRight(base, "/"),
		http: &http.Client{Transport: transport},
	}, nil
}

// Ping 校验与 Engine 的连通性。
func (c *Client) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/_ping", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("docker ping: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("docker ping: status %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) endpoint(path string, query url.Values) string {
	if len(query) > 0 {
		return c.base + path + "?" + query.Encode()
	}
	return c.base + path
}

// do 发送请求并用 JSON 解码响应；非 2xx 统一转成错误（404 用 ErrNotFound 标记）。
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint(path, query), body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("docker %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
		return ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("docker %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("docker %s %s: decode: %w", method, path, err)
	}
	return nil
}

// portMapping 对应 Engine 的 Ports 数组项。
type portMapping struct {
	IP          string `json:"IP"`
	PrivatePort int32  `json:"PrivatePort"`
	PublicPort  int32  `json:"PublicPort"`
	Type        string `json:"Type"`
}

// Container 是容器列表项（Engine /containers/json 的子集）。
type Container struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Created int64             `json:"Created"`
	Ports   []portMapping     `json:"Ports"`
	Command string            `json:"Command"`
	Labels  map[string]string `json:"Labels"`
}

// ListContainers 返回容器列表，all=true 时包含已停止容器。
func (c *Client) ListContainers(ctx context.Context, all bool) ([]Container, error) {
	q := url.Values{}
	if all {
		q.Set("all", "1")
	}
	var out []Container
	if err := c.do(ctx, http.MethodGet, "/containers/json", q, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Mount 是挂载点。
type Mount struct {
	Type        string `json:"Type"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
	RW          bool   `json:"RW"`
}

// Inspect 是容器详情（Engine /containers/{id}/json 的子集）。
type Inspect struct {
	ID      string `json:"Id"`
	Name    string `json:"Name"`
	Image   string `json:"Image"`
	Created string `json:"Created"`
	State   struct {
		Status     string `json:"Status"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
	} `json:"State"`
	Config struct {
		Image  string            `json:"Image"`
		Env    []string          `json:"Env"`
		Labels map[string]string `json:"Labels"`
		Cmd    []string          `json:"Cmd"`
		Tty    bool              `json:"Tty"`
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
		PortBindings map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"PortBindings"`
	} `json:"HostConfig"`
	Mounts []Mount `json:"Mounts"`
}

// InspectContainer 返回容器详情。
func (c *Client) InspectContainer(ctx context.Context, id string) (*Inspect, error) {
	var out Inspect
	if err := c.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSpec 是一次容器创建的输入；ContainerPort 为 0 时不发布端口。
type CreateSpec struct {
	Name          string
	Image         string
	Env           []string
	Cmd           []string
	HostIP        string
	HostPort      int
	ContainerPort int
	Labels        map[string]string
}

// CreateContainer 创建容器并返回容器 ID；同名容器已存在时返回 Engine 的错误。
func (c *Client) CreateContainer(ctx context.Context, spec CreateSpec) (string, error) {
	if strings.TrimSpace(spec.Image) == "" {
		return "", fmt.Errorf("docker create: image is required")
	}
	payload := map[string]any{"Image": spec.Image}
	if len(spec.Env) > 0 {
		payload["Env"] = spec.Env
	}
	if len(spec.Cmd) > 0 {
		payload["Cmd"] = spec.Cmd
	}
	if len(spec.Labels) > 0 {
		payload["Labels"] = spec.Labels
	}
	if spec.ContainerPort > 0 && spec.HostPort > 0 {
		key := fmt.Sprintf("%d/tcp", spec.ContainerPort)
		hostIP := spec.HostIP
		if hostIP == "" {
			hostIP = "127.0.0.1"
		}
		payload["ExposedPorts"] = map[string]any{key: struct{}{}}
		payload["HostConfig"] = map[string]any{
			"PortBindings": map[string]any{
				key: []map[string]string{{"HostIp": hostIP, "HostPort": strconv.Itoa(spec.HostPort)}},
			},
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("docker create: encode: %w", err)
	}
	q := url.Values{}
	if spec.Name != "" {
		q.Set("name", spec.Name)
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.do(ctx, http.MethodPost, "/containers/create", q, bytes.NewReader(raw), &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("docker create: empty container id")
	}
	return out.ID, nil
}

// StartContainer 启动容器。
func (c *Client) StartContainer(ctx context.Context, id string) error {
	return c.Action(ctx, id, "start", nil)
}

// Action 执行 start/stop/restart 这类无入参动作。
func (c *Client) Action(ctx context.Context, id, action string, query url.Values) error {
	return c.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/"+action, query, nil, nil)
}

// RemoveContainer 删除容器，force=true 时强制删除运行中容器。
func (c *Client) RemoveContainer(ctx context.Context, id string, force bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	return c.do(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), q, nil, nil)
}

// Stats 是 /containers/{id}/stats?stream=false 的采样快照。
type Stats struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs  uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemUsage uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64 `json:"usage"`
		Limit uint64 `json:"limit"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	BlkioStats struct {
		IOServiceBytes []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
}

// Stats 取一次资源占用采样。
func (c *Client) Stats(ctx context.Context, id string) (*Stats, error) {
	q := url.Values{"stream": []string{"0"}}
	var out Stats
	if err := c.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/stats", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CPUPercent 计算 CPU 使用率（与 docker stats 的口径一致）。
func (s *Stats) CPUPercent() float64 {
	cpuDelta := float64(s.CPUStats.CPUUsage.TotalUsage) - float64(s.PreCPUStats.CPUUsage.TotalUsage)
	sysDelta := float64(s.CPUStats.SystemUsage) - float64(s.PreCPUStats.SystemUsage)
	cpus := float64(s.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = 1
	}
	if sysDelta <= 0 || cpuDelta <= 0 {
		return 0
	}
	return cpuDelta / sysDelta * cpus * 100
}

// LogLine 是从多路复用日志流中解出的一行。
type LogLine struct {
	Stream string
	Line   string
}

// Logs 打开日志流。调用方负责关闭返回的 ReadCloser，并用 DemuxLogs 读取。
func (c *Client) Logs(ctx context.Context, id string, tail int, timestamps, follow bool) (io.ReadCloser, error) {
	q := url.Values{}
	// Docker Engine 要求显式声明 stdout/stderr 至少其一，缺省两者都取。
	q.Set("stdout", "1")
	q.Set("stderr", "1")
	if tail > 0 {
		q.Set("tail", fmt.Sprintf("%d", tail))
	} else {
		q.Set("tail", "all")
	}
	if timestamps {
		q.Set("timestamps", "1")
	}
	if follow {
		q.Set("follow", "1")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint("/containers/"+url.PathEscape(id)+"/logs", q), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker logs: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
		return nil, fmt.Errorf("docker logs: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return resp.Body, nil
}

// DemuxLogs 逐行解析 Docker 多路复用日志流（8 字节头：stream + 大端长度）。
func DemuxLogs(r io.Reader, emit func(LogLine)) error {
	header := make([]byte, 8)
	pending := map[byte]string{1: "", 2: ""}
	buf := make([]byte, 32<<10)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				flushPending(pending, emit)
				return nil
			}
			return err
		}
		stream := header[0]
		size := int(uint32(header[4])<<24 | uint32(header[5])<<16 | uint32(header[6])<<8 | uint32(header[7]))
		if size <= 0 {
			continue
		}
		if size > len(buf) {
			buf = make([]byte, size)
		}
		if _, err := io.ReadFull(r, buf[:size]); err != nil {
			return err
		}
		name := "stdout"
		if stream == 2 {
			name = "stderr"
		}
		pending[stream] += string(buf[:size])
		var remainder string
		for {
			idx := strings.IndexByte(pending[stream], '\n')
			if idx < 0 {
				break
			}
			remainder = pending[stream][idx+1:]
			line := strings.TrimSuffix(pending[stream][:idx], "\r")
			emit(LogLine{Stream: name, Line: line})
			pending[stream] = remainder
		}
	}
}

func flushPending(pending map[byte]string, emit func(LogLine)) {
	for stream, rest := range pending {
		if rest == "" {
			continue
		}
		name := "stdout"
		if stream == 2 {
			name = "stderr"
		}
		emit(LogLine{Stream: name, Line: strings.TrimSuffix(rest, "\r")})
		pending[stream] = ""
	}
}

// Exec 在容器内执行一次性命令，返回 stdout/stderr/退出码。
func (c *Client) Exec(ctx context.Context, id string, cmd []string, workDir string, timeout time.Duration) (string, string, int, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	create := map[string]any{
		"AttachStdout": true,
		"AttachStderr": true,
		"Tty":          false,
		"Cmd":          cmd,
	}
	if workDir != "" {
		create["WorkingDir"] = workDir
	}
	body, _ := json.Marshal(create)
	var created struct {
		ID string `json:"Id"`
	}
	if err := c.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/exec", nil, strings.NewReader(string(body)), &created); err != nil {
		return "", "", -1, err
	}
	if created.ID == "" {
		return "", "", -1, fmt.Errorf("docker exec: empty exec id")
	}

	startBody := `{"Detach":false,"Tty":false}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.endpoint("/exec/"+url.PathEscape(created.ID)+"/start", nil), strings.NewReader(startBody))
	if err != nil {
		return "", "", -1, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", "", -1, fmt.Errorf("docker exec start: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return "", "", -1, fmt.Errorf("docker exec start: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	sink := &logSink{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		_ = DemuxLogs(resp.Body, sink.add)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		out, errOut := sink.snapshot()
		return out, errOut, -1, fmt.Errorf("docker exec: timeout after %s", timeout)
	case <-ctx.Done():
		out, errOut := sink.snapshot()
		return out, errOut, -1, ctx.Err()
	}
	stdoutStr, stderrStr := sink.snapshot()

	var inspect struct {
		ExitCode int  `json:"ExitCode"`
		Running  bool `json:"Running"`
	}
	if err := c.do(ctx, http.MethodGet, "/exec/"+url.PathEscape(created.ID)+"/json", nil, nil, &inspect); err != nil {
		return stdoutStr, stderrStr, -1, err
	}
	return stdoutStr, stderrStr, inspect.ExitCode, nil
}

// logSink 是并发安全的日志收集器（exec 读取流与超时读取会并发访问）。
type logSink struct {
	mu     sync.Mutex
	stdout strings.Builder
	stderr strings.Builder
}

func (s *logSink) add(l LogLine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.Stream == "stderr" {
		s.stderr.WriteString(l.Line + "\n")
		return
	}
	s.stdout.WriteString(l.Line + "\n")
}

func (s *logSink) snapshot() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stdout.String(), s.stderr.String()
}

// Image 是镜像列表项。
type Image struct {
	ID          string            `json:"Id"`
	RepoTags    []string          `json:"RepoTags"`
	RepoDigests []string          `json:"RepoDigests"`
	Size        int64             `json:"Size"`
	Created     int64             `json:"Created"`
	Labels      map[string]string `json:"Labels"`
}

// ListImages 返回镜像列表。
func (c *Client) ListImages(ctx context.Context, danglingOnly bool) ([]Image, error) {
	q := url.Values{}
	if danglingOnly {
		q.Set("filters", `{"dangling":{"true":true}}`)
	}
	var out []Image
	if err := c.do(ctx, http.MethodGet, "/images/json", q, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveImage 删除镜像。
func (c *Client) RemoveImage(ctx context.Context, id string, force bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	return c.do(ctx, http.MethodDelete, "/images/"+url.PathEscape(id), q, nil, nil)
}

// BuildOptions 是一次镜像构建的输入。
type BuildOptions struct {
	ContextDir string
	Image      string
	Version    string
	Dockerfile string
	BuildArgs  map[string]string
}

// Build 以 tar 上下文调用 /build，逐行回调构建日志；返回最终镜像标签。
func (c *Client) Build(ctx context.Context, opts BuildOptions, emit func(string)) (string, error) {
	body, err := tarContext(opts.ContextDir, opts.Dockerfile)
	if err != nil {
		return "", err
	}

	q := url.Values{}
	// version 作为镜像标签：image:version；未给 version 时按 Docker 缺省打到 latest。
	tag := opts.Image
	if opts.Version != "" && !strings.Contains(tag[strings.LastIndex(tag, "/")+1:], ":") {
		tag = tag + ":" + opts.Version
	}
	q.Set("t", tag)
	if opts.Dockerfile != "" {
		q.Set("dockerfile", opts.Dockerfile)
	}
	if len(opts.BuildArgs) > 0 {
		raw, _ := json.Marshal(opts.BuildArgs)
		q.Set("buildargs", string(raw))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("/build", q), body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-tar")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("docker build: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return "", fmt.Errorf("docker build: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	dec := json.NewDecoder(resp.Body)
	imageID := ""
	for {
		var msg struct {
			Stream      string `json:"stream"`
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
			Aux struct {
				ID string `json:"ID"`
			} `json:"aux"`
		}
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", fmt.Errorf("docker build: decode: %w", err)
		}
		if msg.Error != "" {
			return "", fmt.Errorf("docker build failed: %s", msg.Error)
		}
		if msg.ErrorDetail.Message != "" {
			return "", fmt.Errorf("docker build failed: %s", msg.ErrorDetail.Message)
		}
		if msg.Aux.ID != "" {
			imageID = msg.Aux.ID
		}
		if msg.Stream != "" && emit != nil {
			emit(strings.TrimSuffix(msg.Stream, "\n"))
		}
	}
	if imageID == "" {
		imageID = tag
	}
	return imageID, nil
}

// PushOptions 是一次镜像推送的输入。
type PushOptions struct {
	// Image 是完整镜像引用，含仓库地址与 tag，如 172.17.0.1:5000/fastarch/app:sha-abc1234。
	Image    string
	Username string
	Password string
}

// SplitImageRef 把镜像引用拆成 name 与 tag；没有 tag 时 tag 返回空。
func SplitImageRef(ref string) (name, tag string) {
	name = ref
	lastSlash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > lastSlash {
		name = ref[:i]
		tag = ref[i+1:]
	}
	return name, tag
}

// Push 调用 Engine /images/{name}/push 推送镜像，逐行回调进度输出。
// 认证走 X-Registry-Auth（base64 JSON），与 docker CLI 的登录态无关，
// 因此容器里不需要持久化 ~/.docker/config.json。
func (c *Client) Push(ctx context.Context, opts PushOptions, emit func(string)) error {
	name, tag := SplitImageRef(opts.Image)
	if name == "" {
		return fmt.Errorf("docker push: 镜像名为空")
	}
	q := url.Values{}
	if tag != "" {
		q.Set("tag", tag)
	}
	auth := struct {
		Username      string `json:"username"`
		Password      string `json:"password"`
		ServerAddress string `json:"serveraddress"`
	}{Username: opts.Username, Password: opts.Password}
	// serveraddress 取仓库地址（name 的第一段），Harbor 用它匹配登录域。
	if i := strings.Index(name, "/"); i > 0 {
		auth.ServerAddress = name[:i]
	}
	raw, err := json.Marshal(auth)
	if err != nil {
		return fmt.Errorf("docker push: encode auth: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("/images/"+name+"/push", q), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Registry-Auth", base64.URLEncoding.EncodeToString(raw))
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("docker push: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return fmt.Errorf("docker push: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	dec := json.NewDecoder(resp.Body)
	for {
		var msg struct {
			Status   string `json:"status"`
			Progress string `json:"progress"`
			ID       string `json:"id"`
			Error    string `json:"error"`
			Detail   struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("docker push: decode: %w", err)
		}
		if msg.Detail.Message != "" {
			return fmt.Errorf("docker push failed: %s", msg.Detail.Message)
		}
		if msg.Error != "" {
			return fmt.Errorf("docker push failed: %s", msg.Error)
		}
		if emit != nil && msg.Status != "" {
			line := msg.Status
			if msg.ID != "" {
				line = msg.ID + ": " + line
			}
			if msg.Progress != "" {
				line += " " + msg.Progress
			}
			emit(line)
		}
	}
}
