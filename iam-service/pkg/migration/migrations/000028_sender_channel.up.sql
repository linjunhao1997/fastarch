-- 000028 发送渠道权限码（sender.channel.*）：渠道管理页与 ChannelService 的判权词汇。
-- 幂等：INSERT ... WHERE NOT EXISTS；并补授予已有 sender_admin 角色与 dev 种子用户。
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.channel.create', '渠道创建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.channel.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.channel.get', '渠道查询', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.channel.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.channel.list', '渠道列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.channel.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.channel.update', '渠道更新', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.channel.update');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'sender.channel.delete', '渠道删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'sender')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'sender.channel.delete');

-- 已存在的 sender 管理角色（dev 种子 sender_admin）绑定全部 sender.* 权限码
INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code LIKE 'sender.%'
WHERE r.code IN ('sender_admin')
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );
