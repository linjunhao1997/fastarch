-- 000029 投递异常（死信）权限码 sender.deadletter.*：异常页与重投/忽略接口的判权词汇。
-- 幂等：INSERT ... WHERE NOT EXISTS；并补授予已有 sender_admin 角色。
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.deadletter.list', '投递异常列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.deadletter.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.deadletter.requeue', '投递异常重投', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.deadletter.requeue');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.deadletter.discard', '投递异常忽略', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.deadletter.discard');

INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code LIKE 'sender.%'
WHERE r.code IN ('sender_admin')
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );
