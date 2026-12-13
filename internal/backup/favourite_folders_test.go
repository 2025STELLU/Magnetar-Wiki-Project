package backup

import (
	"path/filepath"
	"testing"
)

func TestFavouriteFoldersStayPrivateOnSiteExport(t *testing.T) {
	ctx := t.Context()
	source := twoSites(t)
	conn := connect(t, source)
	_, err := conn.Exec(ctx, `
INSERT INTO magnetar_favourite_folder (site_id,user_id,name)
SELECT a.site_id,aa.user_id,'private name'
FROM web_article a JOIN web_article_authors aa ON aa.article_id=a.id;
INSERT INTO web_articlefavourite (article_id,user_id,created_at,folder_id)
SELECT a.id,g.user_id,now(),g.id
FROM web_article a JOIN magnetar_favourite_folder g ON g.site_id=a.site_id`)
	if err != nil {
		t.Fatal(err)
	}
	for _, site := range []string{"leaving", ""} {
		t.Run("site_"+site, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "folders"+Extension)
			if _, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: site}); err != nil {
				t.Fatal(err)
			}
			target := scratch(t)
			if _, err := Restore(ctx, out, RestoreOptions{DSN: target}); err != nil {
				t.Fatal(err)
			}
			restored := connect(t, target)
			var folders, stars, filed int
			if err := restored.QueryRow(ctx, `
SELECT (SELECT count(*) FROM magnetar_favourite_folder), count(*), count(folder_id)
FROM web_articlefavourite`).Scan(&folders, &stars, &filed); err != nil {
				t.Fatal(err)
			}
			if site == "" {
				if folders != 2 || stars != 2 || filed != 2 {
					t.Fatalf("full restore lost folders: %d/%d/%d", folders, stars, filed)
				}
			} else if folders != 0 || stars != 1 || filed != 0 {
				t.Fatalf("site export leaked private folders: %d/%d/%d", folders, stars, filed)
			}
		})
	}
}
