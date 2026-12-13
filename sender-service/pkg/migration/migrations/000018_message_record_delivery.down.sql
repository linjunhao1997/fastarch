DELETE FROM `t_dict_item` WHERE id IN (2000000000000000203, 2000000000000000204);

ALTER TABLE `t_message_record`
  DROP INDEX `uk_t_message_record_dedupe`,
  DROP INDEX `idx_t_message_record_dispatch`,
  DROP COLUMN `last_error`,
  DROP COLUMN `next_retry_at`,
  DROP COLUMN `retry_count`,
  DROP COLUMN `dedupe_key`;
