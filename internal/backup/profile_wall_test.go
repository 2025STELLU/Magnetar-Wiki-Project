package backup

import (
	"path/filepath"
	"testing"
)

func TestProfileWallSiteExport(t *testing.T) {
	ctx := t.Context()
	source := twoSites(t)
	conn := connect(t, source)
	_, err := conn.Exec(ctx, `
INSERT INTO magnetar_wall_message(site_id,owner_id,author_id,body)
SELECT s.id,u.id,u.id,s.slug FROM web_site s JOIN web_user u ON u.username=s.slug||'-author';
INSERT INTO magnetar_wall_message(site_id,owner_id,author_id,body)
SELECT s.id,u.id,u.id,NULL FROM web_site s JOIN web_user u ON u.username=s.slug||'-author';
INSERT INTO magnetar_wall_message(site_id,owner_id,author_id,parent_id,body)
SELECT m.site_id,m.owner_id,u.id,m.id,'reply'
FROM magnetar_wall_message m CROSS JOIN web_user u WHERE u.username='staying-author'`)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "wall"+Extension)
	if _, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: "leaving"}); err != nil {
		t.Fatal(err)
	}
	target := scratch(t)
	if _, err := Restore(ctx, out, RestoreOptions{DSN: target}); err != nil {
		t.Fatal(err)
	}
	restored := connect(t, target)
	var n, parents, redacted, other int
	err = restored.QueryRow(ctx, `
SELECT count(*),count(parent_id),count(*) FILTER (WHERE body IS NULL),
       count(*) FILTER (WHERE body='staying')
FROM magnetar_wall_message`).Scan(&n, &parents, &redacted, &other)
	if err != nil || n != 3 || parents != 1 || redacted != 0 || other != 0 {
		t.Fatalf("wall rows=%d, parents=%d, removed=%d, other site=%d; err=%v", n, parents, redacted, other, err)
	}
}
