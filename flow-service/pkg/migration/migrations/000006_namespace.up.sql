-- 000006 数据命名空间隔离（ADR-0010）：业务表加 namespace_id。
-- t_menu/t_dict_type/t_work_role 等功能配置表保持 application_id 不动。
-- application_id 在这些表中保留为系统标记（flow=3），仅 namespace_id 承担数据隔离。

ALTER TABLE `t_task`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  ADD KEY `idx_task_namespace` (`namespace_id`);

ALTER TABLE `t_question`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  ADD KEY `idx_question_namespace` (`namespace_id`);

ALTER TABLE `t_event`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  ADD KEY `idx_event_namespace` (`namespace_id`);

ALTER TABLE `t_artifact`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  ADD KEY `idx_artifact_namespace` (`namespace_id`);

-- 员工档案原本无应用列（账号弱引用 IAM）；按 ADR-0010 纳入数据隔离。
ALTER TABLE `t_member`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `id`,
  ADD KEY `idx_member_namespace` (`namespace_id`);

UPDATE `t_task` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
UPDATE `t_question` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
UPDATE `t_event` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
UPDATE `t_artifact` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
UPDATE `t_member` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
