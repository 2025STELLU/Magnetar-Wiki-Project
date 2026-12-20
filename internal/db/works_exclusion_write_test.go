package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestWorksExclusionPreservesLegacyAndGuardsEdits(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	siteID := universeSiteID(t, d)
	one := worksArticle(t, d, siteID, "_default")
	reserved := worksArticle(t, d, siteID, "_default")
	two := worksArticle(t, d, siteID, "_default")
	for _, id := range []int64{one, reserved, two} {
		if err := d.SaveWork(ctx, Work{ArticleID: id, Kind: "chapter", Status: "published", WordCount: 42}); err != nil {
			t.Fatal(err)
		}
	}
	series, err := d.CreateSeries(ctx, siteID, nil, fmt.Sprintf("Eligibility %d", time.Now().UnixNano()), "", "ongoing")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.pool.Exec(context.Background(), "DELETE FROM magnetar_series WHERE id = $1", series) })
	if err := d.SetSeriesEntries(ctx, series, []int64{one, reserved, two}); err != nil {
		t.Fatal(err)
	}
	var before, ref string
	if err := d.pool.QueryRow(ctx, "SELECT home_page FROM web_site WHERE id = $1", siteID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := d.pool.QueryRow(ctx, "SELECT complete_full_name::text FROM web_article WHERE id = $1", reserved).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(ctx, "UPDATE web_site SET home_page = $2 WHERE id = $1", siteID, ref); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.pool.Exec(context.Background(), "UPDATE web_site SET home_page = $2 WHERE id = $1", siteID, before)
	})

	if err := d.SaveWork(ctx, Work{ArticleID: reserved, Kind: "story", Status: "draft"}); !errors.Is(err, ErrWorkIneligible) {
		t.Fatalf("special page updated through SaveWork: %v", err)
	}
	if err := d.SetSeriesEntries(ctx, series, []int64{reserved}); !errors.Is(err, ErrWorkIneligible) {
		t.Fatalf("special page accepted by SetSeriesEntries: %v", err)
	}
	if rows, err := d.SeriesEntries(ctx, siteID, series); err != nil || len(rows) != 2 || rows[0].ArticleID != one || rows[1].ArticleID != two || rows[1].Position != 1 {
		t.Fatalf("invalid update persisted, or chapter gap: %v %v", rows, err)
	}
	if err := d.SetSeriesEntries(ctx, series, []int64{two, one}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WorkPlace(ctx, reserved); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old row visible: %v", err)
	}
	place, err := d.WorkPlace(ctx, one)
	if err != nil || place.Chapters != 2 || place.Prev == nil || place.Prev.ArticleID != two || place.Position != 1 {
		t.Fatalf("wrong neighbors after edit: %+v %v", place, err)
	}
	var count int
	if err := d.pool.QueryRow(ctx, "SELECT count(*) FROM magnetar_series_entry WHERE series_id=$1", series).Scan(&count); err != nil || count != 3 {
		t.Fatalf("legacy entry was erased: %d %v", count, err)
	}
	var savedKind string
	var savedWords int
	if err := d.pool.QueryRow(ctx, "SELECT kind, word_count FROM magnetar_work WHERE article_id=$1", reserved).Scan(&savedKind, &savedWords); err != nil || savedKind != "chapter" || savedWords != 42 {
		t.Fatalf("legacy metadata altered: %s %d %v", savedKind, savedWords, err)
	}
}
