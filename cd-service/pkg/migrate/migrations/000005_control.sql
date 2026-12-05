
CREATE TABLE IF NOT EXISTS `t_menu` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `parent_id` bigint DEFAULT '0',
  `application_id` bigint DEFAULT NULL,
  `name` varchar(64) DEFAULT NULL,
  `path` varchar(128) DEFAULT NULL,
  `icon` varchar(64) DEFAULT NULL,
  `sort` int DEFAULT '0',
  `permission_code` varchar(64) DEFAULT NULL,
  `status` varchar(16) DEFAULT 'enabled',
  `version` bigint DEFAULT NULL,
  `created_by` varchar(64) DEFAULT NULL,
  `updated_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_t_menu_parent_id` (`parent_id`),
  KEY `idx_t_menu_application_id` (`application_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `t_dict_type` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `code` varchar(64) DEFAULT NULL,
  `application_id` bigint DEFAULT NULL,
  `name` varchar(64) DEFAULT NULL,
  `remark` varchar(255) DEFAULT NULL,
  `status` varchar(16) DEFAULT 'enabled',
  `version` bigint DEFAULT NULL,
  `created_by` varchar(64) DEFAULT NULL,
  `updated_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_dict_app_code` (`application_id`, `code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `t_dict_item` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `type_id` bigint DEFAULT NULL,
  `label` varchar(64) DEFAULT NULL,
  `value` varchar(64) DEFAULT NULL,
  `sort` int DEFAULT '0',
  `status` varchar(16) DEFAULT 'enabled',
  `version` bigint DEFAULT NULL,
  `created_by` varchar(64) DEFAULT NULL,
  `updated_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_t_dict_item_type_id` (`type_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000001, 0, 5, '容器', '/cd/containers', 'CloudServerOutlined', 1, 'cd.container.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000001);
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000002, 0, 5, '镜像', '/cd/images', 'ContainerOutlined', 2, 'cd.image.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000002);
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000003, 0, 5, '集群', '/cd/clusters', 'ClusterOutlined', 3, 'cd.cluster.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000003);
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000004, 0, 5, '工作负载', '/cd/workloads', 'DeploymentUnitOutlined', 4, 'cd.workload.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000004);
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000005, 0, 5, '菜单管理', '/cd/menu_management', 'MenuOutlined', 5, 'cd.menu.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000005);
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000006, 0, 5, '字典管理', '/cd/dict_management', 'BookOutlined', 6, 'cd.dict.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000006);

INSERT INTO t_dict_type (id, code, application_id, name, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000011, 'workload_kind', 5, '工作负载类型', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_type WHERE id = 5000000000000000011);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000101, 5000000000000000011, 'Deployment', 'deployment', 1, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000101);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000102, 5000000000000000011, 'StatefulSet', 'statefulset', 2, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000102);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000103, 5000000000000000011, 'DaemonSet', 'daemonset', 3, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000103);

INSERT INTO t_dict_type (id, code, application_id, name, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000012, 'container_state', 5, '容器状态', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_type WHERE id = 5000000000000000012);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000201, 5000000000000000012, '运行中', 'running', 1, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000201);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000202, 5000000000000000012, '已停止', 'exited', 2, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000202);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000203, 5000000000000000012, '已创建', 'created', 3, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 5000000000000000203);
