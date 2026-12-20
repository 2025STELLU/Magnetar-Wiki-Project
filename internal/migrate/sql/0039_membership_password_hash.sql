-- compat: compatible
-- Leave previously configured shared membership passwords usable until an
-- operator rotates or disables them; newer settings never store plaintext.
ALTER TABLE web_site ADD COLUMN membership_password_hash text NOT NULL DEFAULT '';
