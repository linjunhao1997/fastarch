-- 000030 down：撤销投递健康权限码与授权。
DELETE FROM t_r_role_permission WHERE permission_id IN (SELECT id FROM t_permission WHERE code = 'sender.health.get');
DELETE FROM t_permission WHERE code = 'sender.health.get';
