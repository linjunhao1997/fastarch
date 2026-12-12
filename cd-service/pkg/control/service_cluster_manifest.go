package control

import (
	"context"
	"encoding/json"
	"strings"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/model"
	"cd-service/pkg/runtime/k8s"
)

// GetWorkloadManifest 返回「期望 YAML」与「实际 YAML」：
//   - 期望 YAML 来自 cd 里登记的 t_workload_spec，按同一套渲染逻辑生成（不提交集群）；
//   - 实际 YAML 通过 K8s API 回读真实对象。
//
// 未登记的（例如 kubectl 手工建的）只返回实际 YAML，spec_found=false。
func (s *ClusterService) GetWorkloadManifest(ctx context.Context, ref *cd_v1.WorkloadRef) (*cd_v1.WorkloadManifest, error) {
	if ref == nil || ref.Namespace == "" || ref.Name == "" {
		return nil, statusError(ErrInvalid)
	}
	client, err := s.reg.Client(ref.Cluster)
	if err != nil {
		return nil, statusError(err)
	}

	actual, err := client.ManifestYAML(ctx, ref.Namespace, ref.Kind, ref.Name)
	if err != nil {
		return nil, statusError(err)
	}
	out := &cd_v1.WorkloadManifest{ActualYaml: actual}

	spec, err := s.specs.Get(ctx, ref.Namespace, ref.Name)
	if err != nil {
		return nil, statusError(err)
	}
	if spec == nil {
		return out, nil
	}

	out.SpecFound = true
	out.DesiredReplicas = spec.Replicas
	out.ContainerPort = spec.ContainerPort
	out.Image = spec.Image
	out.Source = spec.Source

	// 期望态目前只覆盖 Deployment 形态（StatefulSet/DaemonSet 仍是手工维护）。
	kind := strings.ToLower(strings.TrimSpace(ref.Kind))
	if kind == "" || kind == "deployment" {
		rendered, err := k8s.RenderAppYAML(appSpecOf(spec))
		if err != nil {
			return nil, statusError(err)
		}
		out.DesiredYaml = rendered
	}
	return out, nil
}

// appSpecOf 把库里的期望状态映射成渲染器输入。
func appSpecOf(spec *model.WorkloadSpec) k8s.AppSpec {
	version := ""
	if idx := strings.LastIndex(spec.Image, ":"); idx >= 0 && idx > strings.LastIndex(spec.Image, "/") {
		version = spec.Image[idx+1:]
	}
	var env map[string]string
	if strings.TrimSpace(spec.EnvJSON) != "" {
		_ = json.Unmarshal([]byte(spec.EnvJSON), &env)
	}
	var labels map[string]string
	if strings.TrimSpace(spec.LabelsJSON) != "" {
		_ = json.Unmarshal([]byte(spec.LabelsJSON), &labels)
	}
	return k8s.AppSpec{
		Namespace:       spec.Namespace,
		Name:            spec.Name,
		Image:           spec.Image,
		Version:         version,
		Replicas:        int(spec.Replicas),
		ContainerPort:   int(spec.ContainerPort),
		ServicePort:     int(spec.ServicePort),
		HealthPath:      spec.HealthPath,
		IngressHost:     spec.IngressHost,
		ImagePullSecret: spec.ImagePullSecret,
		Env:             env,
		ExtraLabels:     labels,
		ResourcesJSON:   spec.ResourcesJSON,
	}
}
