-- compat: compatible
-- A subsite's uploads may live on the shared files host as "<files host>/<slug>"
-- instead of its own "media-<domain>" host. Either form marks a console-made
-- subsite, and so a universe. The sandbox site is never a universe.
CREATE OR REPLACE FUNCTION magnetar_is_universe(site bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM web_site s
        WHERE s.id = site
          AND s.slug <> 'sandbox'
          AND starts_with(s.domain, s.slug || '.')
          AND (s.media_domain = 'media-' || s.domain
               OR (s.media_domain LIKE '%/' || s.slug AND position('/' IN s.media_domain) > 1)))
$$;
