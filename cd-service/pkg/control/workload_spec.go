package control

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"cd-service/pkg/model"
)

// WorkloadSpecStore 存取工作负载的期望状态（端口、副本数、镜像等通用配置）。
// 集群里的实际对象不落库：cd 只负责「渲染期望」+「回读实际」两件事。
type WorkloadSpecStore struct {
	db *gorm.DB
}

// NewWorkloadSpecStore 构造期望状态存储。
func NewWorkloadSpecStore(db *gorm.DB) *WorkloadSpecStore {
	return &WorkloadSpecStore{db: db}
}

// Get 按 命名空间+名称 取期望状态；不存在时返回 (nil, nil)，方便上层区分「未登记」。
func (s *WorkloadSpecStore) Get(ctx context.Context, namespace, name string) (*model.WorkloadSpec, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var out model.WorkloadSpec
	err := s.db.WithContext(ctx).
		Where("namespace = ? AND name = ?", namespace, name).
		Take(&out).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &out, nil
}

// List 列出期望状态；namespace、source 为空表示不过滤。
func (s *WorkloadSpecStore) List(ctx context.Context, namespace, source string) ([]model.WorkloadSpec, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	q := s.db.WithContext(ctx).Order("namespace, name")
	if namespace != "" {
		q = q.Where("namespace = ?", namespace)
	}
	if source != "" {
		q = q.Where("source = ?", source)
	}
	var out []model.WorkloadSpec
	if err := q.Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// Upsert 按 命名空间+名称 写入或更新期望状态，并把 update_time 刷新为当前时间。
func (s *WorkloadSpecStore) Upsert(ctx context.Context, spec *model.WorkloadSpec) error {
	if s == nil || s.db == nil {
		return ErrUnavailable
	}
	if spec.Kind == "" {
		spec.Kind = "deployment"
	}
	if spec.Replicas <= 0 {
		spec.Replicas = 1
	}
	if spec.ContainerPort <= 0 {
		spec.ContainerPort = 80
	}
	if spec.ServicePort <= 0 {
		spec.ServicePort = spec.ContainerPort
	}
	now := time.Now()
	if spec.CreateTime.IsZero() {
		spec.CreateTime = now
	}
	spec.UpdateTime = now
	return s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "namespace"}, {Name: "name"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"kind", "app_code", "image", "replicas", "container_port", "service_port",
				"health_path", "ingress_host", "image_pull_secret", "env_json",
				"resources_json", "labels_json", "source", "update_time",
			}),
		}).
		Create(spec).Error
}
