-- compat: compatible

-- The log entry survives page renames. Clearing an inbox never resets thanks.
CREATE TABLE magnetar_revision_thanks (
    entry_id bigint NOT NULL REFERENCES web_articlelogentry(id) ON DELETE CASCADE,
    sender_id bigint NOT NULL REFERENCES web_user(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (entry_id, sender_id)
);
CREATE INDEX magnetar_revision_thanks_sender ON magnetar_revision_thanks (sender_id, created_at);
