ALTER TABLE `t_run` ADD COLUMN `task_id` VARCHAR(64) NOT NULL DEFAULT '';
CREATE INDEX `idx_run_task` ON `t_run` (`task_id`);
