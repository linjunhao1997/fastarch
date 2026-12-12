package migrate

import "testing"

// 迁移文件开头的说明注释不能被当成「整条语句是注释」而整段跳过，
// 否则会出现「版本号记上了、表却没建」。
func TestSplitStatementsKeepsSQLAfterLeadingComment(t *testing.T) {
	raw := `-- 建一张新表
CREATE TABLE t_demo (id INT);

-- 再灌一行种子
INSERT INTO t_demo (id) VALUES (1) ON DUPLICATE KEY UPDATE id = id;
`
	got := splitStatements(raw)
	if len(got) != 2 {
		t.Fatalf("期望 2 条语句，实际 %d 条：%#v", len(got), got)
	}
	if want := "CREATE TABLE t_demo (id INT)"; got[0] != want {
		t.Fatalf("第一条语句不对：%q", got[0])
	}
	if want := "INSERT INTO t_demo (id) VALUES (1) ON DUPLICATE KEY UPDATE id = id"; got[1] != want {
		t.Fatalf("第二条语句不对：%q", got[1])
	}
}

func TestSplitStatementsSkipsPureComment(t *testing.T) {
	if got := splitStatements("-- 只有注释\n"); len(got) != 0 {
		t.Fatalf("纯注释不应产生语句：%#v", got)
	}
}
