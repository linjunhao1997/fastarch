ALTER TABLE `t_homepage`
  DROP INDEX `uk_t_homepage_ns`,
  ADD UNIQUE KEY `uk_t_homepage_app` (`application_id`),
  DROP COLUMN `namespace_id`;

ALTER TABLE `t_homepage_release`
  DROP KEY `idx_t_homepage_release_ns_time`,
  DROP INDEX `uk_t_homepage_release_ns_version`,
  ADD UNIQUE KEY `uk_t_homepage_release_app_version` (`application_id`, `version`),
  ADD KEY `idx_t_homepage_release_app_time` (`application_id`, `published_at`),
  DROP COLUMN `namespace_id`;
