-- compat: compatible
-- A dynamic filter, not a cleanup: archived work rows/serial positions stay
-- intact if a page is repurposed as navigation, or becomes a work again.
-- Existing versions can still restore old records after this migration.

-- Home settings accept display-style references, whereas stored article
-- names are Wikidot slugs. Canonical spelling must agree with the redirect
-- in article.RedirectTarget; the ordinary ASCII case is allocation-light.
CREATE FUNCTION magnetar_work_home_ref(ref text) RETURNS text
LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE AS $$
DECLARE
    value text := btrim(ref);
BEGIN
    IF value = '' THEN RETURN 'main'; END IF;
    IF value COLLATE "C" !~ '^[a-z0-9_:A-Z-]+$' THEN
        value := normalize(value, NFD);
        -- Unicode Mn ranges (Go unicode.Mn), not every non-ASCII character:
        -- a combining mark is removed, while an unsupported letter leaves
        -- a dash between ASCII words. Used only for non-canonical settings.
        value := regexp_replace(value COLLATE "C",
            U&'[\0300-\036F\0483-\0487\0591-\05BD\05BF\05C1-\05C2\05C4-\05C5\05C7\0610-\061A' ||
            U&'\064B-\065F\0670\06D6-\06DC\06DF-\06E4\06E7-\06E8\06EA-\06ED\0711\0730-\074A' ||
            U&'\07A6-\07B0\07EB-\07F3\07FD\0816-\0819\081B-\0823\0825-\0827\0829-\082D\0859-\085B' ||
            U&'\0898-\089F\08CA-\08E1\08E3-\0902\093A\093C\0941-\0948\094D\0951-\0957\0962-\0963' ||
            U&'\0981\09BC\09C1-\09C4\09CD\09E2-\09E3\09FE\0A01-\0A02\0A3C\0A41-\0A42\0A47-\0A48' ||
            U&'\0A4B-\0A4D\0A51\0A70-\0A71\0A75\0A81-\0A82\0ABC\0AC1-\0AC5\0AC7-\0AC8\0ACD' ||
            U&'\0AE2-\0AE3\0AFA-\0AFF\0B01\0B3C\0B3F\0B41-\0B44\0B4D\0B55-\0B56\0B62-\0B63\0B82\0BC0' ||
            U&'\0BCD\0C00\0C04\0C3C\0C3E-\0C40\0C46-\0C48\0C4A-\0C4D\0C55-\0C56\0C62-\0C63\0C81\0CBC' ||
            U&'\0CBF\0CC6\0CCC-\0CCD\0CE2-\0CE3\0D00-\0D01\0D3B-\0D3C\0D41-\0D44\0D4D\0D62-\0D63' ||
            U&'\0D81\0DCA\0DD2-\0DD4\0DD6\0E31\0E34-\0E3A\0E47-\0E4E\0EB1\0EB4-\0EBC\0EC8-\0ECE' ||
            U&'\0F18-\0F19\0F35\0F37\0F39\0F71-\0F7E\0F80-\0F84\0F86-\0F87\0F8D-\0F97\0F99-\0FBC' ||
            U&'\0FC6\102D-\1030\1032-\1037\1039-\103A\103D-\103E\1058-\1059\105E-\1060\1071-\1074' ||
            U&'\1082\1085-\1086\108D\109D\135D-\135F\1712-\1714\1732-\1733\1752-\1753\1772-\1773' ||
            U&'\17B4-\17B5\17B7-\17BD\17C6\17C9-\17D3\17DD\180B-\180D\180F\1885-\1886\18A9' ||
            U&'\1920-\1922\1927-\1928\1932\1939-\193B\1A17-\1A18\1A1B\1A56\1A58-\1A5E\1A60\1A62' ||
            U&'\1A65-\1A6C\1A73-\1A7C\1A7F\1AB0-\1ABD\1ABF-\1ACE\1B00-\1B03\1B34\1B36-\1B3A\1B3C' ||
            U&'\1B42\1B6B-\1B73\1B80-\1B81\1BA2-\1BA5\1BA8-\1BA9\1BAB-\1BAD\1BE6\1BE8-\1BE9\1BED' ||
            U&'\1BEF-\1BF1\1C2C-\1C33\1C36-\1C37\1CD0-\1CD2\1CD4-\1CE0\1CE2-\1CE8\1CED\1CF4' ||
            U&'\1CF8-\1CF9\1DC0-\1DFF\20D0-\20DC\20E1\20E5-\20F0\2CEF-\2CF1\2D7F\2DE0-\2DFF' ||
            U&'\302A-\302D\3099-\309A\A66F\A674-\A67D\A69E-\A69F\A6F0-\A6F1\A802\A806\A80B' ||
            U&'\A825-\A826\A82C\A8C4-\A8C5\A8E0-\A8F1\A8FF\A926-\A92D\A947-\A951\A980-\A982\A9B3' ||
            U&'\A9B6-\A9B9\A9BC-\A9BD\A9E5\AA29-\AA2E\AA31-\AA32\AA35-\AA36\AA43\AA4C\AA7C\AAB0' ||
            U&'\AAB2-\AAB4\AAB7-\AAB8\AABE-\AABF\AAC1\AAEC-\AAED\AAF6\ABE5\ABE8\ABED\FB1E\FE00-\FE0F' ||
            U&'\FE20-\FE2F\+0101FD\+0102E0\+010376-\+01037A\+010A01-\+010A03\+010A05-\+010A06' ||
            U&'\+010A0C-\+010A0F\+010A38-\+010A3A\+010A3F\+010AE5-\+010AE6\+010D24-\+010D27' ||
            U&'\+010EAB-\+010EAC\+010EFD-\+010EFF\+010F46-\+010F50\+010F82-\+010F85\+011001' ||
            U&'\+011038-\+011046\+011070\+011073-\+011074\+01107F-\+011081\+0110B3-\+0110B6' ||
            U&'\+0110B9-\+0110BA\+0110C2\+011100-\+011102\+011127-\+01112B\+01112D-\+011134\+011173' ||
            U&'\+011180-\+011181\+0111B6-\+0111BE\+0111C9-\+0111CC\+0111CF\+01122F-\+011231\+011234' ||
            U&'\+011236-\+011237\+01123E\+011241\+0112DF\+0112E3-\+0112EA\+011300-\+011301' ||
            U&'\+01133B-\+01133C\+011340\+011366-\+01136C\+011370-\+011374\+011438-\+01143F' ||
            U&'\+011442-\+011444\+011446\+01145E\+0114B3-\+0114B8\+0114BA\+0114BF-\+0114C0' ||
            U&'\+0114C2-\+0114C3\+0115B2-\+0115B5\+0115BC-\+0115BD\+0115BF-\+0115C0\+0115DC-\+0115DD' ||
            U&'\+011633-\+01163A\+01163D\+01163F-\+011640\+0116AB\+0116AD\+0116B0-\+0116B5\+0116B7' ||
            U&'\+01171D-\+01171F\+011722-\+011725\+011727-\+01172B\+01182F-\+011837\+011839-\+01183A' ||
            U&'\+01193B-\+01193C\+01193E\+011943\+0119D4-\+0119D7\+0119DA-\+0119DB\+0119E0' ||
            U&'\+011A01-\+011A0A\+011A33-\+011A38\+011A3B-\+011A3E\+011A47\+011A51-\+011A56' ||
            U&'\+011A59-\+011A5B\+011A8A-\+011A96\+011A98-\+011A99\+011C30-\+011C36\+011C38-\+011C3D' ||
            U&'\+011C3F\+011C92-\+011CA7\+011CAA-\+011CB0\+011CB2-\+011CB3\+011CB5-\+011CB6' ||
            U&'\+011D31-\+011D36\+011D3A\+011D3C-\+011D3D\+011D3F-\+011D45\+011D47\+011D90-\+011D91' ||
            U&'\+011D95\+011D97\+011EF3-\+011EF4\+011F00-\+011F01\+011F36-\+011F3A\+011F40\+011F42' ||
            U&'\+013440\+013447-\+013455\+016AF0-\+016AF4\+016B30-\+016B36\+016F4F\+016F8F-\+016F92' ||
            U&'\+016FE4\+01BC9D-\+01BC9E\+01CF00-\+01CF2D\+01CF30-\+01CF46\+01D167-\+01D169' ||
            U&'\+01D17B-\+01D182\+01D185-\+01D18B\+01D1AA-\+01D1AD\+01D242-\+01D244\+01DA00-\+01DA36' ||
            U&'\+01DA3B-\+01DA6C\+01DA75\+01DA84\+01DA9B-\+01DA9F\+01DAA1-\+01DAAF\+01E000-\+01E006' ||
            U&'\+01E008-\+01E018\+01E01B-\+01E021\+01E023-\+01E024\+01E026-\+01E02A\+01E08F' ||
            U&'\+01E130-\+01E136\+01E2AE\+01E2EC-\+01E2EF\+01E4EC-\+01E4EF\+01E8D0-\+01E8D6' ||
            U&'\+01E944-\+01E94A\+0E0100-\+0E01EF]', '', 'g');
        -- Same one-letter equivalents as wikidot.Normalize, including the
        -- two silent signs. Unmapped scripts are delimiters, not guessed.
        value := translate(value, 'абвгдежзийклмнопрстуфхцчыэюяіїєАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧЫЭЮЯІЇЄьъЬЪ',
                                  'abvgdezziiklmnoprstufhccieuaiieabvgdezziiklmnoprstufhccieuaiie');
        value := regexp_replace(value COLLATE "C", '[^a-zA-Z0-9_:-]+', '-', 'g');
    END IF;
    value := btrim(regexp_replace(btrim(lower(value COLLATE "C"), '-'), ':+', ':', 'g'), ':');
    IF starts_with(value, '_default:') THEN RETURN substr(value, 10); END IF;
    RETURN value;
END $$;

-- This view describes only structural eligibility. Draft/publication state,
-- per-site readership and article ACL must still be checked by callers.
CREATE VIEW magnetar_work_candidates AS
SELECT a.id AS article_id
FROM web_article a
JOIN web_site s ON s.id = a.site_id
WHERE magnetar_is_universe(s.id)
  AND s.slug <> 'sandbox'
  AND NOT starts_with(a.name::text, '_')
  AND lower(a.category::text) NOT IN (
      'nav', 'system', 'search', 'admin', 'forum', 'component', 'theme',
      'fragment', 'template', 'css', 'include', 'help', 'user', 'users',
      'sandbox', 'comment', 'comments')
  AND magnetar_work_home_ref(s.home_page) <> lower(
      CASE WHEN a.category = '_default' THEN a.name::text ELSE a.complete_full_name::text END)
  AND NOT EXISTS (
      SELECT 1 FROM web_category c
      WHERE c.site_id = a.site_id AND (
          lower(btrim(c.nav_top)) IN (lower(a.complete_full_name::text),
              CASE WHEN a.category = '_default' THEN lower(a.name::text) END)
          OR lower(btrim(c.nav_side)) IN (lower(a.complete_full_name::text),
              CASE WHEN a.category = '_default' THEN lower(a.name::text) END)));

CREATE FUNCTION magnetar_work_eligible(article bigint) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT EXISTS(SELECT 1 FROM magnetar_work_candidates c WHERE c.article_id = article)
$$;
