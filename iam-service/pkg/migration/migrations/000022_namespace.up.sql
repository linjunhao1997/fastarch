-- 000022 数据命名空间（ADR-0010）：application 回归功能/控制台语义，业务数据隔离改由 namespace 承担。
-- t_namespace 落 IAM 库，是唯一事实来源；业务服务只存 namespace_id，凭 JWT claim 校验不跨库。

-- 1) 命名空间主表。type 为纯分类标签（organization/project/customer），隔离规则一致。
CREATE TABLE IF NOT EXISTS `t_namespace` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `code` varchar(64) NOT NULL,
  `type` varchar(32) NOT NULL DEFAULT 'organization',
  `name` varchar(128) NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'enabled',
  `version` bigint NOT NULL DEFAULT 1,
  `created_by` varchar(64) DEFAULT NULL,
  `updated_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_t_namespace_code` (`code`),
  KEY `idx_t_namespace_type` (`type`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 2) 用户-命名空间多对多绑定（数据准入）。
CREATE TABLE IF NOT EXISTS `t_r_user_namespace` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint NOT NULL,
  `namespace_id` bigint NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_t_r_user_namespace_user_ns` (`user_id`, `namespace_id`),
  KEY `idx_t_r_user_namespace_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 3) 默认命名空间：存量业务数据整体归入，保证迁移后不会被全部隔离掉。
--    code='default'，type=organization；业务表 namespace_id 回填值取该行 id。
INSERT INTO t_namespace (id, code, type, name, status, version, created_by, updated_by, create_time, update_time)
SELECT 1, 'default', 'organization', '默认命名空间', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_namespace WHERE code = 'default');

-- 4) 存量绑定回填：原 t_r_user_application 表达「可进入哪些应用」，
--    在 namespace 模型下推定为「可访问默认命名空间的数据」。保留原有行不动，
--    仅对已绑定任一应用的用户补一条 default namespace 绑定，避免登录后可进控制台却看不到数据。
INSERT INTO t_r_user_namespace (user_id, namespace_id)
SELECT DISTINCT rua.user_id, ns.id
FROM t_r_user_application rua
JOIN t_namespace ns ON ns.code = 'default'
WHERE NOT EXISTS (
  SELECT 1 FROM t_r_user_namespace x WHERE x.user_id = rua.user_id AND x.namespace_id = ns.id
);
