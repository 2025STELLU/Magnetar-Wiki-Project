-- compat: compatible
-- The sandbox site (slug "sandbox"): each member writes under a category named
-- after them. A page is private until its owner makes it public; this table
-- holds the public ones. Page counts per member are capped by account level.
CREATE TABLE magnetar_sandbox_public (
    article_id bigint PRIMARY KEY REFERENCES web_article(id) ON DELETE CASCADE,
    made_public_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE magnetar_sandbox_quota (
    level int PRIMARY KEY CHECK (level BETWEEN 1 AND 10),
    pages int NOT NULL CHECK (pages >= 0)
);
INSERT INTO magnetar_sandbox_quota (level, pages) VALUES
    (1, 2), (2, 3), (3, 5), (4, 8), (5, 8), (6, 12), (7, 12), (8, 20), (9, 20), (10, 20);
