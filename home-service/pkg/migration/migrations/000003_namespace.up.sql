-- 000003 数据命名空间隔离（ADR-0010）：首页配置业务表加 namespace_id。
-- t_menu 等功能配置表保持 application_id 不动。

ALTER TABLE `t_homepage`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  DROP INDEX `uk_t_homepage_app`,
  ADD UNIQUE KEY `uk_t_homepage_ns` (`namespace_id`);

ALTER TABLE `t_homepage_release`
  ADD COLUMN `namespace_id` bigint NOT NULL DEFAULT 1 AFTER `application_id`,
  DROP INDEX `uk_t_homepage_release_app_version`,
  ADD UNIQUE KEY `uk_t_homepage_release_ns_version` (`namespace_id`, `version`),
  DROP INDEX `idx_t_homepage_release_app_time`,
  ADD KEY `idx_t_homepage_release_ns_time` (`namespace_id`, `published_at`);

UPDATE `t_homepage` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
UPDATE `t_homepage_release` SET `namespace_id` = 1 WHERE `namespace_id` IS NULL OR `namespace_id` <= 0;
