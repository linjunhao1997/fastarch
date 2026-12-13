-- 000030 投递健康权限码 sender.health.get：控制台投递健康看板的判权词汇。
-- 幂等：INSERT ... WHERE NOT EXISTS；并补授予已有 sender_admin 角色。
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.health.get', '投递健康快照', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.health.get');

INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code = 'sender.health.get'
WHERE r.code IN ('sender_admin')
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );
