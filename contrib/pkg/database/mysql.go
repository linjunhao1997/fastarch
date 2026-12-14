// Package database 提供服务通用的数据库初始化助手。
package database

import (
	"fmt"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// NewMySQL 创建 gorm MySQL 连接并执行一次 Ping，连接失败立即返回错误。
//
// DSN 会先经 NormalizeDSN 补上拨号/读写超时：没有超时的话，MySQL 不可达且包被
// 丢弃时进程会静默挂死在启动路径上（活着、不监听、不打日志）。配置加载层
// （config.Load）已经补过一次，这里是给不走配置层直接调用的场景兜底，幂等。
func NewMySQL(dsn string) (*gorm.DB, error) {
	dsn = NormalizeDSN(dsn)

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		// 宪法 XIV：完整性约束由业务层保证，禁止生成物理外键。
		// Schema 变更由 golang-migrate 迁移管理（iam-service/pkg/migration），
		// 禁止在服务启动路径调用 AutoMigrate。
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql db: %w", err)
	}
	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("ping mysql: %w", err)
	}
	return db, nil
}
