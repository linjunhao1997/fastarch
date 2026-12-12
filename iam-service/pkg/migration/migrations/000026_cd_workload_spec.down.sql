-- 000026 down：回滚「工作负载期望状态」权限码。
DELETE FROM t_r_role_permission WHERE permission_id IN (SELECT id FROM t_permission WHERE code = 'cd.workload.spec.update');
DELETE FROM t_permission WHERE code = 'cd.workload.spec.update';
