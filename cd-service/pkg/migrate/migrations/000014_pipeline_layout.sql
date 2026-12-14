-- 仓库形态显式化：原来靠 manifest 有没有值去猜 monorepo，现在由流水线自己声明。
-- 老流水线 layout 留空，语义仍按 manifest 是否为空推断，行为不变。
ALTER TABLE t_pipeline
    ADD COLUMN layout VARCHAR(32) NOT NULL DEFAULT '' COMMENT '仓库形态（字典 repo_layout）' AFTER manifest;

-- 字典：仓库形态（单仓多服务 / 单仓单服务）。
INSERT INTO t_dict_type (id, code, application_id, name, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000013, 'repo_layout', 5, '仓库形态', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_type WHERE id = 5000000000000000013);

INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000301, 5000000000000000013, '单仓多服务', 'monorepo', 1, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000301);

INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000302, 5000000000000000013, '单仓单服务', 'polyrepo', 2, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000302);