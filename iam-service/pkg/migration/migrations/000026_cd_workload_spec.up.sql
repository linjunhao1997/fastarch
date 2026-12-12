-- 000026 cd 工作负载期望状态：编辑端口、副本数、探针、入口域名这些通用配置。
-- 幂等：INSERT ... WHERE NOT EXISTS。

INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.workload.spec.update', '工作负载期望状态', 'api', '编辑工作负载的端口/副本数/探针/域名等通用配置', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.workload.spec.update');

INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code = 'cd.workload.spec.update'
WHERE r.code = 'cd_admin'
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );
