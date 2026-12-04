package model

import "time"

const (
	HomepageReleaseTableName = "t_homepage_release"

	HomepageReleaseColumnId            = "id"
	HomepageReleaseColumnApplicationId = "application_id"
	HomepageReleaseColumnNamespaceId   = "namespace_id"
	HomepageReleaseColumnVersion       = "version"
	HomepageReleaseColumnContentJson   = "content_json"
	HomepageReleaseColumnPublishedAt   = "published_at"
	HomepageReleaseColumnOperator      = "operator"
	HomepageReleaseColumnNote          = "note"
	HomepageReleaseColumnCreatedBy     = "created_by"
	HomepageReleaseColumnCreateTime    = "create_time"
	HomepageReleaseColumnUpdateTime    = "update_time"

	HomepageReleaseFields = "id,application_id,namespace_id,version,content_json,published_at,operator,note,created_by,create_time,update_time"
)

// HomepageRelease 首页发布快照（每次发布/回滚一条，单应用最多保留 20 条）。
type HomepageRelease struct {
	Id            int64      `gorm:"column:id;primaryKey"`
	ApplicationId int64      `gorm:"column:application_id"` // 系统标记：宿主固定应用 id，不参与业务数据隔离（ADR-0010）。
	NamespaceId   int64      `gorm:"column:namespace_id"`
	Version       int64      `gorm:"column:version"`
	ContentJson   string     `gorm:"column:content_json"`
	PublishedAt   *time.Time `gorm:"column:published_at"`
	Operator      string     `gorm:"column:operator"`
	Note          string     `gorm:"column:note"`
	CreatedBy     string     `gorm:"column:created_by"`
	CreateTime    time.Time  `gorm:"column:create_time"`
	UpdateTime    time.Time  `gorm:"column:update_time"`
}

// TableName 返回表名。
func (m *HomepageRelease) TableName() string {
	return HomepageReleaseTableName
}
