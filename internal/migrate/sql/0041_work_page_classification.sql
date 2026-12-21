-- compat: compatible
-- The main site can link to the catalogue without hosting works.

CREATE VIEW magnetar_reader_articles AS
SELECT a.id, a.site_id, a.category, a.name, a.title, a.parent_id, a.locked,
       a.created_at, a.updated_at, a.media_name, a.complete_full_name, s.slug AS site_slug,
       (NOT starts_with(a.name::text, '_')
        AND lower(a.category::text) NOT IN (
            'nav', 'system', 'search', 'admin', 'forum', 'component', 'theme',
            'fragment', 'template', 'css', 'include', 'help', 'user', 'users',
            'sandbox', 'comment', 'comments')
        AND magnetar_work_home_ref(s.home_page) <> lower(
            CASE WHEN a.category = '_default' THEN a.name::text ELSE a.complete_full_name::text END)
        AND NOT EXISTS (
            SELECT 1 FROM web_category c
            WHERE c.site_id = a.site_id AND (
                lower(btrim(c.nav_top)) IN (lower(a.complete_full_name::text),
                    CASE WHEN a.category = '_default' THEN lower(a.name::text) END)
                OR lower(btrim(c.nav_side)) IN (lower(a.complete_full_name::text),
                    CASE WHEN a.category = '_default' THEN lower(a.name::text) END)))) AS regular
FROM web_article a
JOIN web_site s ON s.id = a.site_id;

CREATE OR REPLACE VIEW magnetar_work_candidates AS
SELECT id AS article_id
FROM magnetar_reader_articles
WHERE regular AND site_slug <> 'sandbox' AND magnetar_is_universe(site_id);
