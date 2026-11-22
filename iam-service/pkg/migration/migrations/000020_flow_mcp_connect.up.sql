-- 000020 flow MCP 接入权限：flow.mcp.connect 代表"该账号被允许接入 flow MCP"。
-- 与各工具自身的权限码正交：连得上 ≠ 能操作数据，工具调用仍按 flow.* 各自判权。
-- 按账号授予（挂角色 → 角色权限），不是全局开关。幂等：INSERT ... WHERE NOT EXISTS。

INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.mcp.connect', 'MCP 接入', 'api', '允许通过 MCP 接入任务工作台', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.mcp.connect');
