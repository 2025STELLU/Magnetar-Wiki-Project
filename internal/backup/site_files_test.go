package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSiteBackupRestoresOnlyReferencedFiles(t *testing.T) {
	ctx := t.Context()
	source := twoSites(t)
	conn := connect(t, source)
	_, err := conn.Exec(ctx, `
UPDATE web_site SET icon = '-/sites/' || slug || '.png', auth_icon = '-/sites/' || slug || '-login.png';
UPDATE web_user SET avatar = '-/users/' || username || '.png';
INSERT INTO web_role (site_id, slug, index, name, short_name, is_staff, group_votes,
                       votes_title, inline_visual_mode, profile_visual_mode, color,
                       icon, badge_text, badge_bg, badge_text_color, badge_show_border)
SELECT id, 'curator', 5, 'curator', '', false, false, '', 'hidden', 'hidden',
       '#000000', '-/roles/' || slug || '.svg', '', '#808080', '#ffffff', false FROM web_site;
INSERT INTO web_theme (site_id, slug, name, mode, css, external_url, updated_at)
SELECT id, 'blue', 'Blue', 'inline', '', '', now() FROM web_site;
INSERT INTO web_file (article_id, name, media_name, mime_type, size, created_at, deleted_at)
SELECT id, 'notes.txt', n, 'text/plain', 10, now(), removed
FROM web_article CROSS JOIN (VALUES ('live:1.txt', NULL), ('old.txt', now())) files(n, removed)`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assets := func(site string) []string {
		return []string{
			"media/" + site + "/live%3A1.txt", "media/" + site + "/old.txt",
			"theme/" + site + "/blue.css", "-/roles/" + site + ".svg",
			"-/sites/" + site + ".png", "-/sites/" + site + "-login.png",
			"-/users/" + site + "-author.png",
		}
	}
	all := append(assets("leaving"), assets("staying")...)
	all = append(all, "media/leaving/orphan.txt", "-/roles/unused.svg", "theme/leaving/unused.css")
	for _, rel := range all {
		write(rel)
	}

	for _, site := range []string{"leaving", ""} {
		t.Run("site_"+site, func(t *testing.T) {
			want := all
			if site != "" {
				want = assets(site)
			}
			out := filepath.Join(t.TempDir(), "files"+Extension)
			result, err := Create(ctx, CreateOptions{DSN: source, Files: dir, Output: out, Site: site})
			if err != nil {
				t.Fatal(err)
			}
			if files := result.Manifest.Files; files.Count != len(want) || len(files.Entries) != len(want) {
				t.Fatalf("site %q: files=%v, want %v", site, files.Entries, want)
			}
			target := filepath.Join(t.TempDir(), "restored")
			if _, err := Restore(ctx, out, RestoreOptions{DSN: scratch(t), Files: target}); err != nil {
				t.Fatal(err)
			}
			for _, rel := range want {
				got, err := os.ReadFile(filepath.Join(target, rel))
				if err != nil || string(got) != rel {
					t.Errorf("restored %s = %q, %v", rel, got, err)
				}
			}
		})
	}
}

func TestEmptySiteFilesDoNotMeanFullBackup(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := Manifest{Files: Files{Entries: map[string]string{}}}
	if err := hashFiles(root, &m, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	if !m.Files.Included || m.Files.Count != 0 || len(m.Files.Entries) != 0 {
		t.Fatalf("empty site backed up %v", m.Files)
	}
}

func TestSiteBackupCannotReplaceAnInstallation(t *testing.T) {
	ctx := t.Context()
	source := twoSites(t)
	out := filepath.Join(t.TempDir(), "site"+Extension)
	if _, err := Create(ctx, CreateOptions{DSN: source, Files: t.TempDir(), Output: out, Site: "leaving"}); err != nil {
		t.Fatal(err)
	}

	target := twoSites(t)
	for _, force := range []bool{false, true} {
		if _, err := Restore(ctx, out, RestoreOptions{DSN: target, Force: force}); !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("restore over two sites with force=%t: err=%v, want refusal", force, err)
		}
	}
	var slugs string
	if err := connect(t, target).QueryRow(ctx, "SELECT string_agg(slug, ',' ORDER BY slug) FROM web_site").Scan(&slugs); err != nil || slugs != "leaving,staying" {
		t.Fatalf("existing sites=%q, err=%v", slugs, err)
	}

	// A fresh DB is not enough if the operator reused an existing data-dir.
	target = scratch(t)
	tree := t.TempDir()
	original := filepath.Join(tree, "keep.txt")
	if err := os.WriteFile(original, []byte("other site"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, out, RestoreOptions{DSN: target, Files: tree, Force: true}); err == nil {
		t.Fatal("restored over a non-empty files directory")
	}
	if got, err := os.ReadFile(original); err != nil || string(got) != "other site" {
		t.Fatalf("existing file=%q, err=%v", got, err)
	}
	var untouched bool
	if err := connect(t, target).QueryRow(ctx, "SELECT to_regclass('public.web_site') IS NULL").Scan(&untouched); err != nil || !untouched {
		t.Fatalf("empty target DB modified before files check, err=%v", err)
	}
}
