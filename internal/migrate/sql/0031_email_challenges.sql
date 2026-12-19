-- compat: compatible

ALTER TABLE web_user ADD COLUMN email_pending_revision text NOT NULL DEFAULT '';

CREATE TABLE magnetar_email_challenge (
    site_id bigint NOT NULL REFERENCES web_site(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES web_user(id) ON DELETE CASCADE,
    challenge_id text NOT NULL UNIQUE,
    purpose text NOT NULL CHECK (purpose IN ('verify','activate')),
    target text NOT NULL,
    pending_revision text NOT NULL,
    code_mac bytea NOT NULL CHECK (octet_length(code_mac) = 32),
    expires_at timestamptz NOT NULL,
    recover_until timestamptz NOT NULL,
    sent_at timestamptz NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    PRIMARY KEY (site_id,user_id)
);
CREATE INDEX magnetar_email_challenge_user ON magnetar_email_challenge(user_id);
CREATE TABLE magnetar_email_budget (
    scope text NOT NULL,
    hour timestamptz NOT NULL,
    uses integer NOT NULL CHECK (uses > 0),
    PRIMARY KEY (scope,hour)
);
CREATE INDEX magnetar_email_budget_hour ON magnetar_email_budget(hour);
