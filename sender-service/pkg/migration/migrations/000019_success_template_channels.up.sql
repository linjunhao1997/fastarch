-- 000019 成功通知模板补齐渠道绑定。
--
-- 背景：模板绑多渠道后，「不指定渠道」的调用方（如 cd 发布通知）会把消息广播到
-- 模板绑定的每个渠道。cd 现在不再硬编码 channel，改由模板决定出口；
-- 因此成功模板必须和失败模板有同样的绑定，否则成功通知会静默走 test 模拟投递。
INSERT INTO `t_message_template_channel` (`template_id`, `channel_code`, `sort`, `create_time`)
SELECT s.`id`, f.`channel_code`, f.`sort`, NOW(3)
FROM `t_message_template` s
JOIN `t_message_template_channel` f
  ON f.`template_id` = (SELECT `id` FROM `t_message_template` WHERE `code` = 'cd_release_failed' LIMIT 1)
WHERE s.`code` = 'cd_release_succeeded'
  AND NOT EXISTS (
    SELECT 1 FROM `t_message_template_channel` x
    WHERE x.`template_id` = s.`id` AND x.`channel_code` = f.`channel_code`
  );
