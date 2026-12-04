ALTER TABLE `t_task` DROP KEY `idx_task_namespace`, DROP COLUMN `namespace_id`;
ALTER TABLE `t_question` DROP KEY `idx_question_namespace`, DROP COLUMN `namespace_id`;
ALTER TABLE `t_event` DROP KEY `idx_event_namespace`, DROP COLUMN `namespace_id`;
ALTER TABLE `t_artifact` DROP KEY `idx_artifact_namespace`, DROP COLUMN `namespace_id`;
ALTER TABLE `t_member` DROP KEY `idx_member_namespace`, DROP COLUMN `namespace_id`;
