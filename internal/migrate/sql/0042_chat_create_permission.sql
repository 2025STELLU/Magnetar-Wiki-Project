-- compat: compatible
-- Only seed the original site-admin role when introducing the permission.
-- A later upgrade must not grant it again after an operator clears it.
WITH added AS (
    INSERT INTO auth_permission (name, content_type_id, codename)
    SELECT 'Create chat rooms', id, 'create_chat_rooms'
    FROM django_content_type WHERE app_label = 'web' AND model = 'roles'
    ON CONFLICT (content_type_id, codename) DO NOTHING
    RETURNING id, content_type_id
)
INSERT INTO web_role_permissions (role_id, permission_id)
SELECT r.id, added.id
FROM added
JOIN auth_permission manage ON manage.content_type_id = added.content_type_id
    AND manage.codename = 'manage_site'
JOIN web_role_permissions held ON held.permission_id = manage.id
JOIN web_role r ON r.id = held.role_id
WHERE r.site_id IS NOT NULL AND r.slug = 'admin' AND r.is_staff AND r.index = 0
  AND NOT EXISTS (
      SELECT 1 FROM web_role_restrictions denied
      WHERE denied.role_id = r.id AND denied.permission_id IN (manage.id, added.id)
  )
ON CONFLICT (role_id, permission_id) DO NOTHING;
