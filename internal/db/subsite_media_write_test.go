package db

import (
	"testing"
	"time"
)

func TestSiteCanonicalAttachmentLookup(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	owner, other := scratchSite(t, d), scratchSite(t, d)
	articleID, err := d.CreateArticle(ctx, owner, DefaultCategory, "same-name", "Attachment owner", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	article, err := d.ArticleByID(ctx, owner, articleID)
	if err != nil {
		t.Fatal(err)
	}
	id := scratchFile(t, d, articleID, "report.txt", 5)
	check := func(site int64, want bool) {
		t.Helper()
		got, err := d.ArticleStorageFile(ctx, site, article.MediaName, "report.txt.bin")
		if err != nil || got != want {
			t.Errorf("attachment access for site %d = %t, %v; want %t", site, got, err, want)
		}
	}
	check(owner, true)
	check(other, false)
	if _, _, err := d.SoftDeleteFile(ctx, id, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	check(owner, false)
}
