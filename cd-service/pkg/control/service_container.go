package control

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/runtime/docker"
)

// ContainerService 实现 cd.v1.ContainerService：容器与镜像的查询、生命周期操作、
// 日志流、一次性 exec 与镜像构建。
type ContainerService struct {
	dock    *docker.Client
	workDir string
}

// NewContainerService 构造容器管控面服务。workDir 是镜像构建上下文的根目录。
func NewContainerService(dock *docker.Client, workDir string) *ContainerService {
	return &ContainerService{dock: dock, workDir: workDir}
}

func (s *ContainerService) ListContainers(ctx context.Context, req *cd_v1.ListContainersRequest) (*cd_v1.ListContainersResponse, error) {
	items, err := s.dock.ListContainers(ctx, req.GetAll())
	if err != nil {
		return nil, statusError(err)
	}
	keyword := strings.ToLower(strings.TrimSpace(req.GetKeyword()))
	out := make([]*cd_v1.Container, 0, len(items))
	for _, c := range items {
		if keyword != "" && !strings.Contains(strings.ToLower(c.Image), keyword) &&
			!strings.Contains(strings.ToLower(strings.Join(c.Names, ",")), keyword) {
			continue
		}
		out = append(out, toPBContainer(c))
	}
	return &cd_v1.ListContainersResponse{Items: out, Total: int32(len(out))}, nil
}

func toPBContainer(c docker.Container) *cd_v1.Container {
	ports := make([]*cd_v1.PortMapping, 0, len(c.Ports))
	for _, p := range c.Ports {
		ports = append(ports, &cd_v1.PortMapping{
			HostPort: p.PublicPort, ContainerPort: p.PrivatePort, Protocol: p.Type, HostIp: p.IP,
		})
	}
	names := make([]string, 0, len(c.Names))
	for _, n := range c.Names {
		names = append(names, strings.TrimPrefix(n, "/"))
	}
	return &cd_v1.Container{
		Id:      c.ID,
		Name:    strings.Join(names, ","),
		Image:   c.Image,
		State:   c.State,
		Status:  c.Status,
		Created: unixTime(c.Created),
		Ports:   ports,
		Command: c.Command,
		Labels:  c.Labels,
	}
}

func unixTime(seconds int64) string {
	if seconds <= 0 {
		return ""
	}
	return time.Unix(seconds, 0).Format(time.RFC3339)
}

func (s *ContainerService) GetContainer(ctx context.Context, req *cd_v1.ContainerRef) (*cd_v1.ContainerDetail, error) {
	info, err := s.dock.InspectContainer(ctx, req.GetId())
	if err != nil {
		return nil, statusError(err)
	}
	summary := &cd_v1.Container{
		Id:      info.ID,
		Name:    strings.TrimPrefix(info.Name, "/"),
		Image:   info.Config.Image,
		State:   info.State.Status,
		Status:  containerStatus(info.State.Status, info.State.StartedAt),
		Created: info.Created,
		Ports:   portMappings(info.HostConfig.PortBindings),
		Command: strings.Join(info.Config.Cmd, " "),
		Labels:  info.Config.Labels,
	}
	detail := &cd_v1.ContainerDetail{
		Summary:       summary,
		RestartPolicy: info.HostConfig.RestartPolicy.Name,
		StartedAt:     info.State.StartedAt,
		FinishedAt:    info.State.FinishedAt,
		Env:           parseEnv(info.Config.Env),
		Mounts:        make([]*cd_v1.Mount, 0, len(info.Mounts)),
	}
	for _, m := range info.Mounts {
		detail.Mounts = append(detail.Mounts, &cd_v1.Mount{
			Type: m.Type, Source: m.Source, Destination: m.Destination, ReadOnly: !m.RW,
		})
	}
	// 资源采样是尽力而为：容器已停止或 Engine 不返回 stats 时不影响详情展示。
	if stats, statsErr := s.dock.Stats(ctx, req.GetId()); statsErr == nil {
		detail.Usage = toPBUsage(stats)
	}
	return detail, nil
}

// containerStatus 把 Docker 的 State.Status 拼成人类可读状态（运行中附带启动时间）。
func containerStatus(state, startedAt string) string {
	if state != "running" {
		return state
	}
	if t, err := time.Parse(time.RFC3339Nano, startedAt); err == nil {
		return fmt.Sprintf("Up since %s", t.Format("2006-01-02 15:04:05"))
	}
	return "Up"
}

// portMappings 把 HostConfig.PortBindings（形如 "80/tcp"）展开成端口映射列表。
func portMappings(bindings map[string][]struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}) []*cd_v1.PortMapping {
	out := make([]*cd_v1.PortMapping, 0, len(bindings))
	for key, list := range bindings {
		containerPort, protocol := key, "tcp"
		if idx := strings.Index(key, "/"); idx >= 0 {
			containerPort, protocol = key[:idx], key[idx+1:]
		}
		port, _ := strconv.Atoi(containerPort)
		for _, b := range list {
			hostPort, _ := strconv.Atoi(b.HostPort)
			out = append(out, &cd_v1.PortMapping{
				ContainerPort: int32(port), Protocol: protocol, HostIp: b.HostIP, HostPort: int32(hostPort),
			})
		}
	}
	return out
}

func parseEnv(env []string) []*cd_v1.EnvVar {
	out := make([]*cd_v1.EnvVar, 0, len(env))
	for _, item := range env {
		key, value, _ := strings.Cut(item, "=")
		out = append(out, &cd_v1.EnvVar{Key: key, Value: value})
	}
	return out
}

func toPBUsage(stats *docker.Stats) *cd_v1.ResourceUsage {
	usage := &cd_v1.ResourceUsage{
		CpuPercent:  stats.CPUPercent(),
		MemoryUsage: stats.MemoryStats.Usage,
		MemoryLimit: stats.MemoryStats.Limit,
	}
	for _, n := range stats.Networks {
		usage.NetworkRx += n.RxBytes
		usage.NetworkTx += n.TxBytes
	}
	for _, b := range stats.BlkioStats.IOServiceBytes {
		switch b.Op {
		case "Read":
			usage.BlockRead += b.Value
		case "Write":
			usage.BlockWrite += b.Value
		}
	}
	return usage
}

func (s *ContainerService) StartContainer(ctx context.Context, req *cd_v1.ContainerRef) (*emptypb.Empty, error) {
	if err := s.dock.Action(ctx, req.GetId(), "start", nil); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *ContainerService) StopContainer(ctx context.Context, req *cd_v1.ContainerRef) (*emptypb.Empty, error) {
	if err := s.dock.Action(ctx, req.GetId(), "stop", nil); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *ContainerService) RestartContainer(ctx context.Context, req *cd_v1.ContainerRef) (*emptypb.Empty, error) {
	if err := s.dock.Action(ctx, req.GetId(), "restart", nil); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *ContainerService) RemoveContainer(ctx context.Context, req *cd_v1.RemoveContainerRequest) (*emptypb.Empty, error) {
	if err := s.dock.RemoveContainer(ctx, req.GetId(), req.GetForce()); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

// StreamContainerLogs 把 Docker 多路复用日志流逐行转成 gRPC 流。
func (s *ContainerService) StreamContainerLogs(req *cd_v1.StreamContainerLogsRequest, stream cd_v1.ContainerService_StreamContainerLogsServer) error {
	ctx := stream.Context()
	tail := int(req.GetTail())
	if tail < 0 {
		tail = 0
	}
	reader, err := s.dock.Logs(ctx, req.GetId(), tail, req.GetTimestamps(), req.GetFollow())
	if err != nil {
		return statusError(err)
	}
	defer reader.Close()

	streamName := req.GetStream()
	var sendErr error
	tty := false
	// TTY 容器的日志是裸流（无 8 字节多路复用头），需要按行透传而非解复用。
	if info, inspectErr := s.dock.InspectContainer(ctx, req.GetId()); inspectErr == nil {
		tty = info.Config.Tty
	}
	if tty {
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			if ctx.Err() != nil {
				break
			}
			if streamName != "" && streamName != "stdout" {
				continue
			}
			if sendErr = stream.Send(&cd_v1.LogLine{Stream: "stdout", Line: scanner.Text()}); sendErr != nil {
				break
			}
		}
		if sendErr == nil {
			sendErr = scanner.Err()
		}
	} else {
		sendErr = docker.DemuxLogs(reader, func(line docker.LogLine) {
			if streamName != "" && streamName != line.Stream {
				return
			}
			if err := stream.Send(&cd_v1.LogLine{Stream: line.Stream, Line: line.Line}); err != nil {
				sendErr = err
			}
		})
	}
	if sendErr != nil && !errors.Is(sendErr, context.Canceled) {
		return statusError(sendErr)
	}
	return nil
}

func (s *ContainerService) ExecContainer(ctx context.Context, req *cd_v1.ExecContainerRequest) (*cd_v1.ExecResult, error) {
	timeout := time.Duration(req.GetTimeoutSeconds()) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if timeout > 5*time.Minute {
		timeout = 5 * time.Minute
	}
	stdout, stderr, code, err := s.dock.Exec(ctx, req.GetId(), req.GetCommand(), req.GetWorkDir(), timeout)
	if err != nil {
		if code < 0 && stdout == "" && stderr == "" {
			return nil, statusError(err)
		}
	}
	return &cd_v1.ExecResult{Stdout: stdout, Stderr: stderr, ExitCode: int32(code)}, nil
}

func (s *ContainerService) ListImages(ctx context.Context, req *cd_v1.ListImagesRequest) (*cd_v1.ListImagesResponse, error) {
	items, err := s.dock.ListImages(ctx, req.GetDanglingOnly())
	if err != nil {
		return nil, statusError(err)
	}
	keyword := strings.ToLower(strings.TrimSpace(req.GetKeyword()))
	out := make([]*cd_v1.Image, 0, len(items))
	for _, img := range items {
		if keyword != "" && !strings.Contains(strings.ToLower(strings.Join(img.RepoTags, ",")), keyword) &&
			!strings.Contains(strings.ToLower(img.ID), keyword) {
			continue
		}
		out = append(out, &cd_v1.Image{
			Id: img.ID, RepoTags: img.RepoTags, RepoDigests: img.RepoDigests,
			Size: img.Size, Created: unixTime(img.Created), Labels: img.Labels,
		})
	}
	return &cd_v1.ListImagesResponse{Items: out, Total: int32(len(out))}, nil
}

func (s *ContainerService) RemoveImage(ctx context.Context, req *cd_v1.RemoveImageRequest) (*emptypb.Empty, error) {
	if err := s.dock.RemoveImage(ctx, req.GetId(), req.GetForce()); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

// BuildImage 以受限于 workDir 的目录为上下文构建镜像，流式下发构建日志。
func (s *ContainerService) BuildImage(req *cd_v1.BuildImageRequest, stream cd_v1.ContainerService_BuildImageServer) error {
	ctx := stream.Context()
	image := strings.TrimSpace(req.GetImage())
	if image == "" {
		return statusError(fmt.Errorf("%w：image 不能为空", ErrInvalid))
	}
	dir, err := s.resolveContextDir(req.GetContextDir())
	if err != nil {
		return statusError(err)
	}
	tag, err := s.dock.Build(ctx, docker.BuildOptions{
		ContextDir: dir,
		Image:      image,
		Version:    req.GetVersion(),
		Dockerfile: req.GetDockerfile(),
		BuildArgs:  req.GetBuildArgs(),
	}, func(line string) {
		_ = stream.Send(&cd_v1.BuildLine{Line: line})
	})
	if err != nil {
		_ = stream.Send(&cd_v1.BuildLine{Line: "构建失败：" + err.Error()})
		return statusError(err)
	}
	_ = stream.Send(&cd_v1.BuildLine{Line: "构建完成：" + tag})
	return nil
}

// resolveContextDir 把相对路径解析到 workDir 下，并拒绝越界路径。
func (s *ContainerService) resolveContextDir(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", fmt.Errorf("%w：构建上下文不能为空", ErrInvalid)
	}
	base, err := filepath.Abs(s.workDir)
	if err != nil {
		return "", statusError(err)
	}
	target := rel
	if !filepath.IsAbs(target) {
		target = filepath.Join(base, rel)
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return "", statusError(err)
	}
	r, err := filepath.Rel(base, target)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w：构建上下文必须位于工作目录内", ErrInvalid)
	}
	return target, nil
}
