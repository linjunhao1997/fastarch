-- 000014 发送记录补投递失败原因：真实渠道投递失败时留痕，便于在消息中心排查。
ALTER TABLE `t_message_record`
  ADD COLUMN `fail_reason` varchar(512) NOT NULL DEFAULT '' AFTER `send_status`;
