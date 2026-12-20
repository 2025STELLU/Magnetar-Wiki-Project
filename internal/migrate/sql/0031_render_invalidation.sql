-- compat: compatible

-- The page render cache keeps rendered wikitext in memory and must forget it
-- whenever something a render reads changes. Every write to such a table
-- sends one notification per statement on magnetar_render; PostgreSQL folds
-- identical notifications within a transaction into one, so a bulk import
-- costs a single message.
CREATE OR REPLACE FUNCTION magnetar_render_changed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('magnetar_render', '');
    RETURN NULL;
END $$;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'web_site', 'web_settings', 'web_category',
        'web_article', 'web_articleversion', 'web_article_tags', 'web_article_authors',
        'web_tag', 'web_tagscategory', 'web_vote', 'web_file',
        'web_user_roles', 'web_role',
        'magnetar_user_name_styles', 'magnetar_level_config', 'magnetar_article_acl'
    ] LOOP
        IF EXISTS (SELECT 1 FROM information_schema.tables
                   WHERE table_schema = current_schema() AND table_name = t) THEN
            EXECUTE format('DROP TRIGGER IF EXISTS magnetar_render_changed ON %I', t);
            EXECUTE format('CREATE TRIGGER magnetar_render_changed
                AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON %I
                FOR EACH STATEMENT EXECUTE FUNCTION magnetar_render_changed()', t);
        END IF;
    END LOOP;
END $$;

-- web_user is written on every sign-in and every XP award, neither of which a
-- render shows, so only a change to what a rendered user link carries counts.
-- A user deleted or added changes how a [[user]] tag resolves.
DROP TRIGGER IF EXISTS magnetar_render_changed ON web_user;
DROP TRIGGER IF EXISTS magnetar_render_changed_upd ON web_user;
CREATE TRIGGER magnetar_render_changed
    AFTER INSERT OR DELETE OR TRUNCATE ON web_user
    FOR EACH STATEMENT EXECUTE FUNCTION magnetar_render_changed();
CREATE TRIGGER magnetar_render_changed_upd
    AFTER UPDATE ON web_user
    FOR EACH ROW
    WHEN ((OLD.username, OLD.wikidot_username, OLD.display_name, OLD.avatar, OLD.type,
           OLD.is_active, OLD.inactive_until)
          IS DISTINCT FROM
          (NEW.username, NEW.wikidot_username, NEW.display_name, NEW.avatar, NEW.type,
           NEW.is_active, NEW.inactive_until))
    EXECUTE FUNCTION magnetar_render_changed();
