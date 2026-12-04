-- 000011 数据命名空间隔离（ADR-0010）：业务表从 application_id（固定系统标记）
-- 迁移到 namespace_id（数据归属单元）。t_menu/t_dict_type 等功能配置表保持 application_id 不动。

ALTER TABLE `t_message_template`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  DROP INDEX `idx_template_app_code`,
  ADD UNIQUE KEY `idx_template_ns_code` (`namespace_id`, `code`),
  ADD KEY `idx_template_namespace_id` (`namespace_id`);

ALTER TABLE `t_message_record`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  DROP INDEX `idx_record_application_id`,
  ADD KEY `idx_record_namespace_id` (`namespace_id`);

-- 存量数据归入默认命名空间（id=1，由 IAM 迁移 000022 定义）；ADD COLUMN 默认值已覆盖，
-- 此 UPDATE 幂等兜底历史 NULL 场景。
UPDATE `t_message_template` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
UPDATE `t_message_record` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
