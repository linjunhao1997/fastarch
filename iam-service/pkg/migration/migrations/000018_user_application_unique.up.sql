-- 000018 用户接入应用绑定去重：DB 层唯一约束 + 清理历史重复行。
-- 背景：000007 建表只有 user_id 普通索引，000016 的 INSERT IGNORE 在无唯一键时
-- 只是普通插入，历史数据已出现同一 (user_id, application_id) 多行。

-- 1) 清理重复行：同一 (user_id, application_id) 只保留 id 最小的一条
DELETE dup FROM `t_r_user_application` dup
JOIN `t_r_user_application` keep
  ON dup.`user_id` = keep.`user_id`
 AND dup.`application_id` = keep.`application_id`
 AND dup.`id` > keep.`id`;

-- 2) 唯一约束：写侧并发重复由 DB 兜底（应用层 ON DUPLICATE KEY UPDATE 空操作）
ALTER TABLE `t_r_user_application`
  ADD UNIQUE KEY `uk_t_r_user_application_user_app` (`user_id`, `application_id`);
