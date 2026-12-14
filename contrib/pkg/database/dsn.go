package database

import (
	"fmt"
	"time"

	mysqldrv "github.com/go-sql-driver/mysql"
)

// 拨号与读写超时的默认值。
//
// go-sql-driver 默认不设任何超时：一旦 MySQL 不可达但 TCP 包被丢弃（宿主重启、
// docker 网络抖动、防火墙黑洞），gorm.Open / Ping 会一直挂着，进程既不监听、
// 也不打日志，健康检查一路红、Pod 里看不到任何线索。补上超时后会在几秒内
// 失败并给出明确原因。
const (
	DefaultConnectTimeout = 5 * time.Second
	DefaultReadTimeout    = 30 * time.Second
	DefaultWriteTimeout   = 30 * time.Second
)

// NormalizeDSN 给 MySQL DSN 补上拨号与读写超时。
//
// 已经显式配置的超时不会被覆盖；无法解析的 DSN 原样返回，交给驱动自己报错，
// 避免这里把配置错误伪装成超时问题。
func NormalizeDSN(raw string) string {
	cfg, err := mysqldrv.ParseDSN(raw)
	if err != nil {
		return raw
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultConnectTimeout
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = DefaultReadTimeout
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = DefaultWriteTimeout
	}
	return cfg.FormatDSN()
}

// RedactDSN 只保留 host/db 用于日志，账号口令一律不打印。
func RedactDSN(dsn string) string {
	cfg, err := mysqldrv.ParseDSN(dsn)
	if err != nil {
		return "(无法解析的 DSN)"
	}
	return fmt.Sprintf("%s/%s", cfg.Addr, cfg.DBName)
}
