-- 回滚 000017：清 flow 权限码与应用登记（flow 自持库的菜单/字典不受影响）。
DELETE FROM t_permission WHERE code LIKE 'flow.%';
DELETE FROM t_application WHERE code = 'flow';
