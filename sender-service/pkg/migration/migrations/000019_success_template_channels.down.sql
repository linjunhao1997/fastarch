-- 000019 回滚。只删除「成功模板独有的绑定」，避免把失败模板原本就有的绑定一并删掉。
DELETE c
FROM `t_message_template_channel` c
JOIN `t_message_template` s ON s.`id` = c.`template_id` AND s.`code` = 'cd_release_succeeded'
WHERE NOT EXISTS (
  SELECT 1 FROM `t_message_template_channel` f
  JOIN `t_message_template` t ON t.`id` = f.`template_id` AND t.`code` = 'cd_release_failed'
  WHERE f.`channel_code` = c.`channel_code`
);
