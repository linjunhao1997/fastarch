ALTER TABLE `t_message_template`
  DROP KEY `idx_template_namespace_id`,
  DROP INDEX `idx_template_ns_code`,
  ADD UNIQUE KEY `idx_template_app_code` (`application_id`, `code`),
  DROP COLUMN `namespace_id`;

ALTER TABLE `t_message_record`
  DROP KEY `idx_record_namespace_id`,
  ADD KEY `idx_record_application_id` (`application_id`),
  DROP COLUMN `namespace_id`;
