-- 回滚：把空壳的 super_admin 角色补回来（授权数据本来就没有，用户绑定无法还原）。
INSERT INTO t_role (code, name, description, status, application_id, is_super_admin, version,
                    created_by, updated_by, create_time, update_time)
SELECT 'super_admin', '超级管理员', '（已废弃）历史遗留角色', 'disabled', 1, 0, 1,
       'migration', 'migration', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_role WHERE code = 'super_admin' AND application_id = 1);
