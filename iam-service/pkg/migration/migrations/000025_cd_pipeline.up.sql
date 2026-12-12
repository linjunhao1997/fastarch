-- 000025 cd 流水线配置权限：M0 新增流水线新建/更新/停用。
-- 幂等：INSERT ... WHERE NOT EXISTS。

INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.pipeline.manage', '流水线配置', 'api', '新建/更新/停用流水线', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.pipeline.manage');

INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code = 'cd.pipeline.manage'
WHERE r.code = 'cd_admin'
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );
