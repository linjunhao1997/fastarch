DELETE FROM t_r_role_permission
WHERE permission_id IN (SELECT id FROM t_permission WHERE code LIKE 'sender.channel.%');

DELETE FROM t_permission WHERE code LIKE 'sender.channel.%';
