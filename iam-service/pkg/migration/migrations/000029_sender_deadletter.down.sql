-- 000029 回滚：删掉本次新增的权限码与角色绑定。
DELETE rp FROM t_r_role_permission rp
JOIN t_permission p ON p.id = rp.permission_id
WHERE p.code IN ('sender.deadletter.list', 'sender.deadletter.requeue', 'sender.deadletter.discard');

DELETE FROM t_permission WHERE code IN ('sender.deadletter.list', 'sender.deadletter.requeue', 'sender.deadletter.discard');
