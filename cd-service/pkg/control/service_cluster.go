package control

import (
	"bufio"
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/runtime/k8s"
)

// ClusterService 实现 cd.v1.ClusterService：集群、命名空间、节点、工作负载、Pod、
// 事件与一次性 exec。集群清单来自服务端配置，不提供运行时注册。
type ClusterService struct {
	reg   *k8s.Registry
	specs *WorkloadSpecStore
}

// NewClusterService 构造 K8s 管控面服务；specs 是工作负载期望状态存储（可为 nil）。
func NewClusterService(reg *k8s.Registry, specs *WorkloadSpecStore) *ClusterService {
	return &ClusterService{reg: reg, specs: specs}
}

// ListClusters 返回配置中的集群，并逐个探活。
func (s *ClusterService) ListClusters(ctx context.Context, _ *emptypb.Empty) (*cd_v1.ListClustersResponse, error) {
	cfgs := s.reg.Configs()
	out := make([]*cd_v1.Cluster, 0, len(cfgs))
	defaultName := s.reg.DefaultName()
	for _, cfg := range cfgs {
		item := &cd_v1.Cluster{Name: cfg.Name, Status: "unreachable", IsDefault: cfg.Name == defaultName}
		client, err := s.reg.Client(cfg.Name)
		if err == nil {
			item.Server = client.ServerAddress()
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			version, verr := client.Version(pingCtx)
			cancel()
			if verr == nil {
				item.Status = "ok"
				item.Version = version
			}
		}
		out = append(out, item)
	}
	return &cd_v1.ListClustersResponse{Items: out}, nil
}

// GetClusterSummary 汇总集群规模。
func (s *ClusterService) GetClusterSummary(ctx context.Context, req *cd_v1.ClusterRef) (*cd_v1.ClusterSummary, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	counts, err := client.Counts(ctx)
	if err != nil {
		return nil, statusError(err)
	}
	version, _ := client.Version(ctx)
	return &cd_v1.ClusterSummary{
		Cluster:     client.Name,
		Nodes:       counts.Nodes,
		Namespaces:  counts.Namespaces,
		Workloads:   counts.Workloads,
		Pods:        counts.Pods,
		PodsRunning: counts.PodsRunning,
		Version:     version,
		Server:      client.ServerAddress(),
	}, nil
}

// ListNamespaces 列出命名空间。
func (s *ClusterService) ListNamespaces(ctx context.Context, req *cd_v1.ClusterRef) (*cd_v1.ListNamespacesResponse, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	items, err := client.ListNamespaces(ctx)
	if err != nil {
		return nil, statusError(err)
	}
	out := make([]*cd_v1.Namespace, 0, len(items))
	for _, ns := range items {
		out = append(out, &cd_v1.Namespace{Name: ns.Name, Status: ns.Status, Created: formatTime(ns.Created)})
	}
	return &cd_v1.ListNamespacesResponse{Items: out}, nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

// ListNodes 列出节点。
func (s *ClusterService) ListNodes(ctx context.Context, req *cd_v1.ClusterRef) (*cd_v1.ListNodesResponse, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	items, err := client.ListNodes(ctx)
	if err != nil {
		return nil, statusError(err)
	}
	out := make([]*cd_v1.Node, 0, len(items))
	for _, n := range items {
		out = append(out, &cd_v1.Node{
			Name: n.Name, Status: n.Status, Roles: n.Roles, Version: n.Version,
			InternalIp: n.InternalIP, OsImage: n.OSImage, ContainerRuntime: n.ContainerRuntime,
			Created: formatTime(n.Created), Schedulable: n.Schedulable,
		})
	}
	return &cd_v1.ListNodesResponse{Items: out}, nil
}

// ListWorkloads 列出指定命名空间（及可选 kind）下的工作负载。
func (s *ClusterService) ListWorkloads(ctx context.Context, req *cd_v1.ListWorkloadsRequest) (*cd_v1.ListWorkloadsResponse, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	if strings.TrimSpace(req.GetNamespace()) == "" {
		return nil, statusError(fmt.Errorf("%w：namespace 不能为空", ErrInvalid))
	}
	items, err := client.ListWorkloads(ctx, req.GetNamespace(), req.GetKind())
	if err != nil {
		return nil, statusError(err)
	}
	out := make([]*cd_v1.Workload, 0, len(items))
	for _, w := range items {
		out = append(out, toPBWorkload(w))
	}
	return &cd_v1.ListWorkloadsResponse{Items: out, Total: int32(len(out))}, nil
}

func toPBWorkload(w k8s.Workload) *cd_v1.Workload {
	return &cd_v1.Workload{
		Cluster: w.Cluster, Namespace: w.Namespace, Kind: w.Kind, Name: w.Name,
		DesiredReplicas: w.DesiredReplicas, ReadyReplicas: w.ReadyReplicas,
		AvailableReplicas: w.AvailableReplicas, Images: w.Images,
		Created: formatTime(w.Created), Labels: w.Labels,
	}
}

// CreateWorkload 创建 Deployment。
func (s *ClusterService) CreateWorkload(ctx context.Context, req *cd_v1.CreateWorkloadRequest) (*cd_v1.Workload, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	if strings.TrimSpace(req.GetImage()) == "" || strings.TrimSpace(req.GetName()) == "" {
		return nil, statusError(fmt.Errorf("%w：name/image 不能为空", ErrInvalid))
	}
	w, err := client.CreateDeployment(ctx, k8s.CreateDeploymentRequest{
		Namespace:     req.GetNamespace(),
		Name:          req.GetName(),
		Image:         req.GetImage(),
		Replicas:      req.GetReplicas(),
		ContainerPort: req.GetContainerPort(),
		Labels:        req.GetLabels(),
		Env:           req.GetEnv(),
	})
	if err != nil {
		return nil, statusError(err)
	}
	return toPBWorkload(*w), nil
}

// ScaleWorkload 调整副本数。
func (s *ClusterService) ScaleWorkload(ctx context.Context, req *cd_v1.ScaleWorkloadRequest) (*cd_v1.Workload, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	w, err := client.Scale(ctx, req.GetNamespace(), req.GetKind(), req.GetName(), req.GetReplicas())
	if err != nil {
		return nil, statusError(err)
	}
	return toPBWorkload(*w), nil
}

// RestartWorkload 触发滚动重启。
func (s *ClusterService) RestartWorkload(ctx context.Context, req *cd_v1.WorkloadRef) (*emptypb.Empty, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	if err := client.Restart(ctx, req.GetNamespace(), req.GetKind(), req.GetName()); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

// DeleteWorkload 删除工作负载。
func (s *ClusterService) DeleteWorkload(ctx context.Context, req *cd_v1.WorkloadRef) (*emptypb.Empty, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	if err := client.Delete(ctx, req.GetNamespace(), req.GetKind(), req.GetName()); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

// ListPods 列出 Pod。
func (s *ClusterService) ListPods(ctx context.Context, req *cd_v1.ListPodsRequest) (*cd_v1.ListPodsResponse, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	items, err := client.ListPods(ctx, req.GetNamespace(), req.GetWorkload())
	if err != nil {
		return nil, statusError(err)
	}
	out := make([]*cd_v1.Pod, 0, len(items))
	for _, p := range items {
		out = append(out, &cd_v1.Pod{
			Cluster: p.Cluster, Namespace: p.Namespace, Name: p.Name, Phase: p.Phase,
			Node: p.Node, Ip: p.IP, RestartCount: p.RestartCount, Images: p.Images,
			Created: formatTime(p.Created), StatusReason: p.StatusReason,
		})
	}
	return &cd_v1.ListPodsResponse{Items: out, Total: int32(len(out))}, nil
}

// DeletePod 删除单个 Pod（由控制器重建）。
func (s *ClusterService) DeletePod(ctx context.Context, req *cd_v1.PodRef) (*emptypb.Empty, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	if err := client.DeletePod(ctx, req.GetNamespace(), req.GetName()); err != nil {
		return nil, statusError(err)
	}
	return &emptypb.Empty{}, nil
}

// StreamPodLogs 把 Pod 日志流逐行转成 gRPC 流。
func (s *ClusterService) StreamPodLogs(req *cd_v1.StreamPodLogsRequest, stream cd_v1.ClusterService_StreamPodLogsServer) error {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return statusError(err)
	}
	ctx := stream.Context()
	reader, err := client.PodLogs(ctx, req.GetNamespace(), req.GetName(), req.GetContainer(),
		int(req.GetTail()), req.GetTimestamps(), req.GetFollow())
	if err != nil {
		return statusError(err)
	}
	defer reader.Close()

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if err := stream.Send(&cd_v1.LogLine{Stream: "stdout", Line: scanner.Text()}); err != nil {
			return nil
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return statusError(err)
	}
	return nil
}

// ExecPod 在 Pod 内执行一次性命令。
func (s *ClusterService) ExecPod(ctx context.Context, req *cd_v1.ExecPodRequest) (*cd_v1.ExecResult, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	timeout := time.Duration(req.GetTimeoutSeconds()) * time.Second
	result, err := client.ExecPod(ctx, req.GetNamespace(), req.GetName(), req.GetContainer(), req.GetCommand(), timeout)
	if err != nil {
		return nil, statusError(err)
	}
	return &cd_v1.ExecResult{Stdout: result.Stdout, Stderr: result.Stderr, ExitCode: int32(result.ExitCode)}, nil
}

// ListEvents 列出最近事件。
func (s *ClusterService) ListEvents(ctx context.Context, req *cd_v1.ListEventsRequest) (*cd_v1.ListEventsResponse, error) {
	client, err := s.reg.Client(req.GetCluster())
	if err != nil {
		return nil, statusError(err)
	}
	items, err := client.ListEvents(ctx, req.GetNamespace(), int(req.GetLimit()))
	if err != nil {
		return nil, statusError(err)
	}
	out := make([]*cd_v1.K8SEvent, 0, len(items))
	for _, e := range items {
		out = append(out, &cd_v1.K8SEvent{
			Time: formatTime(e.Time), Type: e.Type, Reason: e.Reason, Object: e.Object,
			Message: e.Message, Count: int64(e.Count), Namespace: e.Namespace,
		})
	}
	return &cd_v1.ListEventsResponse{Items: out}, nil
}
