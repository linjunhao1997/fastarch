package migrate

import (
	"embed"
	"fmt"
	"log"
	"path"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

//go:embed migrations/*.sql
var files embed.FS

type applied struct {
	Version int    `gorm:"column:version;primaryKey"`
	Name    string `gorm:"column:name;size:255"`
}

func (applied) TableName() string { return "schema_migrations" }

// Run 按文件名顺序执行未应用的迁移，失败时返回错误让服务 fail-fast。
func Run(db *gorm.DB) error {
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INT NOT NULL PRIMARY KEY,
		name VARCHAR(255) NOT NULL,
		applied_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`).Error; err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := files.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	done := map[int]bool{}
	var rows []applied
	if err := db.Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		done[r.Version] = true
	}

	for _, name := range names {
		version, err := parseVersion(name)
		if err != nil {
			return err
		}
		if done[version] {
			continue
		}
		raw, err := files.ReadFile(path.Join("migrations", name))
		if err != nil {
			return err
		}
		statements := splitStatements(string(raw))
		err = db.Transaction(func(tx *gorm.DB) error {
			for _, stmt := range statements {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
			}
			return tx.Create(&applied{Version: version, Name: name}).Error
		})
		if err != nil {
			return err
		}
		log.Printf("INFO migration applied version=%d name=%s", version, name)
	}
	return nil
}

func parseVersion(name string) (int, error) {
	base := strings.TrimSuffix(name, ".sql")
	idx := strings.IndexByte(base, '_')
	if idx <= 0 {
		return 0, fmt.Errorf("invalid migration filename: %s", name)
	}
	v, err := strconv.Atoi(base[:idx])
	if err != nil {
		return 0, fmt.Errorf("invalid migration version %s: %w", name, err)
	}
	return v, nil
}

func splitStatements(raw string) []string {
	parts := strings.Split(raw, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		// 只剥掉语句前的注释行：整段以 -- 开头就丢弃会把「注释 + 建表」整条跳过，
		// 结果版本号记上了但对象没建（曾踩过）。
		s := stripLeadingComments(p)
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

// stripLeadingComments 去掉语句前面的空行与 "--" 注释行，返回真正的 SQL。
func stripLeadingComments(s string) string {
	for {
		s = strings.TrimSpace(s)
		if !strings.HasPrefix(s, "--") {
			return s
		}
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			return ""
		}
		s = s[idx+1:]
	}
}
