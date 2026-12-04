package model

import "time"

// Namespace 数据命名空间（t_namespace，ADR-0010）：
// 数据归属单元，type 为纯分类标签（organization/project/customer），规则一致。
// 与 Application（业务系统/控制台）正交；code 全局唯一，创建后不可变。
type Namespace struct {
	Id         int64     `gorm:"column:id;primaryKey"`
	Code       string    `gorm:"column:code;size:64;uniqueIndex"`
	Type       string    `gorm:"column:type;size:32;index"`
	Name       string    `gorm:"column:name;size:128"`
	Status     string    `gorm:"column:status;size:16;default:enabled"`
	Version    int64     `gorm:"column:version"`
	CreatedBy  string    `gorm:"column:created_by;size:64"`
	UpdatedBy  string    `gorm:"column:updated_by;size:64"`
	CreateTime time.Time `gorm:"column:create_time"`
	UpdateTime time.Time `gorm:"column:update_time"`
}

func (n *Namespace) TableName() string { return "t_namespace" }

const (
	NamespaceColumnId         = "id"
	NamespaceColumnCode       = "code"
	NamespaceColumnType       = "type"
	NamespaceColumnName       = "name"
	NamespaceColumnStatus     = "status"
	NamespaceColumnVersion    = "version"
	NamespaceColumnCreatedBy  = "created_by"
	NamespaceColumnUpdatedBy  = "updated_by"
	NamespaceColumnCreateTime = "create_time"
	NamespaceColumnUpdateTime = "update_time"
)

var NamespaceFields = []string{
	NamespaceColumnId, NamespaceColumnCode, NamespaceColumnType, NamespaceColumnName,
	NamespaceColumnStatus, NamespaceColumnVersion, NamespaceColumnCreatedBy,
	NamespaceColumnUpdatedBy, NamespaceColumnCreateTime, NamespaceColumnUpdateTime,
}

// 命名空间 type 枚举（纯标签，隔离规则一致）。
const (
	NamespaceTypeOrganization = "organization"
	NamespaceTypeProject      = "project"
	NamespaceTypeCustomer     = "customer"
)
