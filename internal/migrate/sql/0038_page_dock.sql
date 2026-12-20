-- compat: compatible
-- Which parts of a page's bottom bar a superuser has turned off. "all" hides
-- the whole bar; any other entry names one button. No row means all shown.
CREATE TABLE magnetar_page_dock (
    article_id bigint PRIMARY KEY REFERENCES web_article(id) ON DELETE CASCADE,
    hidden text[] NOT NULL
);
