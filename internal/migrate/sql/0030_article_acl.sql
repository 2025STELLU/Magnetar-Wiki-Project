-- compat: breaking

-- Earlier servers cannot enforce a page's explicit denials. The upgrade is
-- additive: an article with no rows still inherits the existing policy.
CREATE TABLE magnetar_article_acl (
    article_id bigint NOT NULL REFERENCES web_article(id) ON DELETE CASCADE,
    role_id bigint REFERENCES web_role(id) ON DELETE CASCADE,
    user_id bigint REFERENCES web_user(id) ON DELETE CASCADE,
    permission text NOT NULL CHECK (permission IN (
        'edit_articles', 'tag_articles', 'move_articles', 'lock_articles',
        'manage_article_files', 'delete_articles', 'manage_article_authors'
    )),
    allowed boolean NOT NULL,
    CHECK ((role_id IS NULL) <> (user_id IS NULL)),
    UNIQUE (article_id, role_id, permission),
    UNIQUE (article_id, user_id, permission)
);
CREATE INDEX magnetar_article_acl_role ON magnetar_article_acl (role_id) WHERE role_id IS NOT NULL;
CREATE INDEX magnetar_article_acl_user ON magnetar_article_acl (user_id) WHERE user_id IS NOT NULL;
