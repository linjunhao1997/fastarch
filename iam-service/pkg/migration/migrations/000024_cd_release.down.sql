DELETE FROM t_r_role_permission
WHERE permission_id IN (
  SELECT id FROM t_permission
  WHERE code IN ('cd.release.list', 'cd.release.get', 'cd.release.create',
    'cd.release.approve', 'cd.release.reject', 'cd.release.rollback', 'cd.webhook.list')
);

DELETE FROM t_permission
WHERE code IN ('cd.release.list', 'cd.release.get', 'cd.release.create',
  'cd.release.approve', 'cd.release.reject', 'cd.release.rollback', 'cd.webhook.list');
