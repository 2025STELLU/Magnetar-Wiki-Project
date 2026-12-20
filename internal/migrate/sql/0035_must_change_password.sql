-- compat: compatible

-- An administrator who creates an account may require its owner to choose a
-- new password at first sign-in. Earlier servers ignore the flag.
ALTER TABLE web_user ADD COLUMN must_change_password boolean NOT NULL DEFAULT false;
