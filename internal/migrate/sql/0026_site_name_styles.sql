-- compat: breaking

-- Global styles were visible on every existing site. Give each its own
-- copy, not a fallback that can leak into a new site or undo a local clear.
ALTER TABLE magnetar_user_name_styles RENAME TO magnetar_user_name_styles_legacy;
ALTER TABLE magnetar_user_name_styles_legacy
    RENAME CONSTRAINT magnetar_user_name_styles_pkey TO magnetar_user_name_styles_legacy_pkey;

CREATE TABLE magnetar_user_name_styles (
    site_id bigint NOT NULL REFERENCES web_site (id) ON DELETE CASCADE,
    LIKE magnetar_user_name_styles_legacy INCLUDING DEFAULTS,
    PRIMARY KEY (site_id, user_id),
    FOREIGN KEY (user_id) REFERENCES web_user (id) ON DELETE CASCADE,
    FOREIGN KEY (updated_by) REFERENCES web_user (id) ON DELETE SET NULL
);

INSERT INTO magnetar_user_name_styles
    (site_id, user_id, font_family, color, gradient_from, gradient_to, gradient_direction, updated_by, updated_at)
SELECT s.id, n.user_id, n.font_family, n.color, n.gradient_from, n.gradient_to, n.gradient_direction, n.updated_by, n.updated_at
FROM web_site s CROSS JOIN magnetar_user_name_styles_legacy n;

-- Restore replays the schema before loading data. Always keep the archive
-- table, but leave rows in it only when there was no site to receive them.
DELETE FROM magnetar_user_name_styles_legacy
WHERE EXISTS (SELECT 1 FROM magnetar_user_name_styles);
