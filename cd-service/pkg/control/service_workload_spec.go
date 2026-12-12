package control

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/model"
)

// GetWorkloadSpec 读期望状态；没登记过时返回 found=false 的空壳，让前端进入「新建登记」形态。
func (s *ClusterService) GetWorkloadSpec(ctx context.Context, ref *cd_v1.WorkloadRef) (*cd_v1.WorkloadSpec, error) {
	if ref == nil || strings.TrimSpace(ref.GetNamespace()) == "" || strings.TrimSpace(ref.GetName()) == "" {
		return nil, statusError(fmt.Errorf("%w：namespace/name 不能为空", ErrInvalid))
	}
	spec, err := s.specs.Get(ctx, ref.GetNamespace(), ref.GetName())
	if err != nil {
		return nil, statusError(err)
	}
	if spec == nil {
		return &cd_v1.WorkloadSpec{
			Cluster:   ref.GetCluster(),
			Namespace: ref.GetNamespace(),
			Name:      ref.GetName(),
			Kind:      kindOrDefault(ref.GetKind()),
			Found:     false,
		}, nil
	}
	return toPBWorkloadSpec(ref.GetCluster(), spec), nil
}

// UpdateWorkloadSpec 登记/修改期望状态。只写库，不 apply 集群：
// 平台服务仍由 kubectl 落盘，流水线应用在下次发布时按新配置渲染。
func (s *ClusterService) UpdateWorkloadSpec(ctx context.Context, req *cd_v1.UpdateWorkloadSpecRequest) (*cd_v1.WorkloadSpec, error) {
	if req == nil || strings.TrimSpace(req.GetNamespace()) == "" || strings.TrimSpace(req.GetName()) == "" {
		return nil, statusError(fmt.Errorf("%w：namespace/name 不能为空", ErrInvalid))
	}
	in := model.WorkloadSpec{
		Namespace:       strings.TrimSpace(req.GetNamespace()),
		Name:            strings.TrimSpace(req.GetName()),
		Kind:            kindOrDefault(req.GetKind()),
		Image:           strings.TrimSpace(req.GetImage()),
		Replicas:        req.GetReplicas(),
		ContainerPort:   req.GetContainerPort(),
		ServicePort:     req.GetServicePort(),
		HealthPath:      strings.TrimSpace(req.GetHealthPath()),
		IngressHost:     strings.TrimSpace(req.GetIngressHost()),
		ImagePullSecret: strings.TrimSpace(req.GetImagePullSecret()),
		EnvJSON:         strings.TrimSpace(req.GetEnvJson()),
		ResourcesJSON:   strings.TrimSpace(req.GetResourcesJson()),
		LabelsJSON:      strings.TrimSpace(req.GetLabelsJson()),
	}
	if err := validateSpec(&in); err != nil {
		return nil, statusError(err)
	}

	existing, err := s.specs.Get(ctx, in.Namespace, in.Name)
	if err != nil {
		return nil, statusError(err)
	}
	if existing != nil {
		// app_code / source / 创建时间跟随既有登记，编辑不改变归属。
		in.AppCode = existing.AppCode
		in.Source = existing.Source
		in.CreateTime = existing.CreateTime
	}
	if in.Source == "" {
		in.Source = model.WorkloadSourcePlatform
	}
	if err := s.specs.Upsert(ctx, &in); err != nil {
		return nil, statusError(err)
	}
	return toPBWorkloadSpec(req.GetCluster(), &in), nil
}

// validateSpec 把明显写错的配置挡在入库前，避免渲染出跑不起来的清单。
func validateSpec(spec *model.WorkloadSpec) error {
	if spec.Image == "" {
		return fmt.Errorf("%w：镜像不能为空", ErrInvalid)
	}
	if spec.Replicas < 1 || spec.Replicas > 200 {
		return fmt.Errorf("%w：副本数需在 1~200 之间", ErrInvalid)
	}
	if spec.ContainerPort < 1 || spec.ContainerPort > 65535 {
		return fmt.Errorf("%w：容器端口需在 1~65535 之间", ErrInvalid)
	}
	if spec.ServicePort < 1 || spec.ServicePort > 65535 {
		return fmt.Errorf("%w：Service 端口需在 1~65535 之间", ErrInvalid)
	}
	if spec.HealthPath != "" && !strings.HasPrefix(spec.HealthPath, "/") {
		return fmt.Errorf("%w：健康检查路径需以 / 开头", ErrInvalid)
	}
	if strings.Contains(spec.IngressHost, "://") || strings.Contains(spec.IngressHost, "/") {
		return fmt.Errorf("%w：入口域名只填主机名，不要带协议或路径", ErrInvalid)
	}
	for _, field := range []struct {
		name string
		raw  string
	}{
		{"env_json", spec.EnvJSON},
		{"resources_json", spec.ResourcesJSON},
		{"labels_json", spec.LabelsJSON},
	} {
		if field.raw == "" {
			continue
		}
		if !json.Valid([]byte(field.raw)) {
			return fmt.Errorf("%w：%s 不是合法 JSON", ErrInvalid, field.name)
		}
	}
	// 环境变量和标签要求扁平 map[string]string；资源配额按 corev1.ResourceRequirements 的
	// requests/limits 结构校验，避免写进去却在渲染时被静默丢掉。
	if spec.EnvJSON != "" {
		var env map[string]string
		if err := json.Unmarshal([]byte(spec.EnvJSON), &env); err != nil {
			return fmt.Errorf("%w：env_json 需要是 {\"KEY\":\"value\"} 形式", ErrInvalid)
		}
	}
	if spec.LabelsJSON != "" {
		var labels map[string]string
		if err := json.Unmarshal([]byte(spec.LabelsJSON), &labels); err != nil {
			return fmt.Errorf("%w：labels_json 需要是 {\"key\":\"value\"} 形式", ErrInvalid)
		}
	}
	if spec.ResourcesJSON != "" {
		var resources struct {
			Requests map[string]string `json:"requests"`
			Limits   map[string]string `json:"limits"`
		}
		if err := json.Unmarshal([]byte(spec.ResourcesJSON), &resources); err != nil {
			return fmt.Errorf("%w：resources_json 只支持 requests/limits 对象", ErrInvalid)
		}
	}
	return nil
}

func kindOrDefault(kind string) string {
	if k := strings.ToLower(strings.TrimSpace(kind)); k != "" {
		return k
	}
	return "deployment"
}

func toPBWorkloadSpec(cluster string, spec *model.WorkloadSpec) *cd_v1.WorkloadSpec {
	return &cd_v1.WorkloadSpec{
		Cluster:         cluster,
		Namespace:       spec.Namespace,
		Name:            spec.Name,
		Kind:            kindOrDefault(spec.Kind),
		AppCode:         spec.AppCode,
		Image:           spec.Image,
		Replicas:        spec.Replicas,
		ContainerPort:   spec.ContainerPort,
		ServicePort:     spec.ServicePort,
		HealthPath:      spec.HealthPath,
		IngressHost:     spec.IngressHost,
		ImagePullSecret: spec.ImagePullSecret,
		EnvJson:         spec.EnvJSON,
		ResourcesJson:   spec.ResourcesJSON,
		LabelsJson:      spec.LabelsJSON,
		Source:          spec.Source,
		Found:           true,
		UpdateTime:      formatTime(spec.UpdateTime),
	}
}
