CREATE TABLE IF NOT EXISTS `t_pipeline` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `code` VARCHAR(64) NOT NULL,
  `name` VARCHAR(128) NOT NULL DEFAULT '',
  `image` VARCHAR(255) NOT NULL DEFAULT '',
  `build_context` VARCHAR(255) NOT NULL DEFAULT '',
  `container_port` INT NOT NULL DEFAULT 0,
  `health_path` VARCHAR(128) NOT NULL DEFAULT '',
  `description` TEXT NULL,
  `enabled` TINYINT(1) NOT NULL DEFAULT 1,
  `create_time` DATETIME(3) NOT NULL,
  `update_time` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_pipeline_code` (`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS `t_environment` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `code` VARCHAR(64) NOT NULL,
  `name` VARCHAR(128) NOT NULL DEFAULT '',
  `runtime` VARCHAR(64) NOT NULL DEFAULT 'wslc',
  `url` VARCHAR(255) NOT NULL DEFAULT '',
  `port` INT NOT NULL DEFAULT 0,
  `requires_approval` TINYINT(1) NOT NULL DEFAULT 0,
  `current_release_id` BIGINT NOT NULL DEFAULT 0,
  `previous_release_id` BIGINT NOT NULL DEFAULT 0,
  `current_version` VARCHAR(64) NOT NULL DEFAULT '',
  `previous_version` VARCHAR(64) NOT NULL DEFAULT '',
  `status` VARCHAR(32) NOT NULL DEFAULT 'ready',
  `create_time` DATETIME(3) NOT NULL,
  `update_time` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_environment_code` (`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS `t_run` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `pipeline_id` BIGINT NOT NULL,
  `environment_id` BIGINT NOT NULL,
  `kind` VARCHAR(16) NOT NULL DEFAULT 'release',
  `version` VARCHAR(64) NOT NULL DEFAULT '',
  `image` VARCHAR(255) NOT NULL DEFAULT '',
  `status` VARCHAR(32) NOT NULL DEFAULT 'pending',
  `stage` VARCHAR(32) NOT NULL DEFAULT 'queued',
  `log` LONGTEXT NULL,
  `error` TEXT NULL,
  `operator` VARCHAR(64) NOT NULL DEFAULT '',
  `started_at` DATETIME(3) NULL,
  `finished_at` DATETIME(3) NULL,
  `create_time` DATETIME(3) NOT NULL,
  `update_time` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_run_env` (`environment_id`),
  KEY `idx_run_pipeline` (`pipeline_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS `t_release` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `pipeline_id` BIGINT NOT NULL,
  `environment_id` BIGINT NOT NULL,
  `run_id` BIGINT NOT NULL,
  `version` VARCHAR(64) NOT NULL DEFAULT '',
  `image` VARCHAR(255) NOT NULL DEFAULT '',
  `status` VARCHAR(32) NOT NULL DEFAULT 'deployed',
  `create_time` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_release_env` (`environment_id`),
  KEY `idx_release_run` (`run_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS `t_approval` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `run_id` BIGINT NOT NULL,
  `status` VARCHAR(32) NOT NULL DEFAULT 'pending',
  `comment` TEXT NULL,
  `approver` VARCHAR(64) NOT NULL DEFAULT '',
  `decided_at` DATETIME(3) NULL,
  `create_time` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_approval_run` (`run_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
