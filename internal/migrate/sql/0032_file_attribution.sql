-- compat: compatible

-- A file without an explicit submission has no recorded attribution or license.
-- Never backfill this from page licenses, the upload account or media names.
ALTER TABLE web_file ADD COLUMN attribution jsonb;
ALTER TABLE web_file ADD CONSTRAINT web_file_attribution_object
    CHECK (attribution IS NULL OR jsonb_typeof(attribution) = 'object');
