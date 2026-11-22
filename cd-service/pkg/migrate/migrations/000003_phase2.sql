ALTER TABLE `t_pipeline` ADD COLUMN `repo_url` VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE `t_pipeline` ADD COLUMN `branch_filter` VARCHAR(255) NOT NULL DEFAULT 'main';
ALTER TABLE `t_pipeline` ADD COLUMN `webhook_secret` VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE `t_pipeline` ADD COLUMN `version_strategy` VARCHAR(32) NOT NULL DEFAULT 'commit';
ALTER TABLE `t_pipeline` ADD COLUMN `webhook_environment` VARCHAR(64) NOT NULL DEFAULT 'dev';
CREATE TABLE IF NOT EXISTS `t_webhook_event` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `pipeline_id` BIGINT NOT NULL,
  `provider` VARCHAR(32) NOT NULL DEFAULT '',
  `event` VARCHAR(32) NOT NULL DEFAULT '',
  `repo` VARCHAR(255) NOT NULL DEFAULT '',
  `ref` VARCHAR(255) NOT NULL DEFAULT '',
  `branch` VARCHAR(128) NOT NULL DEFAULT '',
  `tag` VARCHAR(128) NOT NULL DEFAULT '',
  `commit_sha` VARCHAR(64) NOT NULL DEFAULT '',
  `version` VARCHAR(64) NOT NULL DEFAULT '',
  `run_id` BIGINT NOT NULL DEFAULT 0,
  `status` VARCHAR(32) NOT NULL DEFAULT '',
  `message` TEXT NULL,
  `payload_hash` VARCHAR(64) NOT NULL DEFAULT '',
  `create_time` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_webhook_pipeline_time` (`pipeline_id`, `create_time`),
  KEY `idx_webhook_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
UPDATE `t_pipeline` SET `repo_url` = 'github.com/linjunhao1997/fastarch', `branch_filter` = 'main', `webhook_secret` = 'cicd-phase2-demo-2026', `version_strategy` = 'commit', `webhook_environment` = 'dev' WHERE `code` = 'demo-web';
