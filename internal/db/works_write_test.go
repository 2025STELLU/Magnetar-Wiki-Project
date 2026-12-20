package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestCountWords(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int
	}{
		{"", 0},
		{"黑暗包裹的故事", 7},
		{"Hello, world!", 2},
		{"它说 don't panic 两次。", 6},
		{"SCP-173 收容", 4},
	} {
		if got := CountWords(c.in); got != c.want {
			t.Errorf("CountWords(%q) = %d, want %d", c.in, got, c.want)
		}
	}
	if ReadingMinutes(0) != 0 || ReadingMinutes(1) != 1 || ReadingMinutes(301) != 2 {
		t.Errorf("ReadingMinutes rounds wrong")
	}
}

func worksArticle(t *testing.T, d *DB, siteID int64, category string) int64 {
	t.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("works-%d", time.Now().UnixNano())
	var id int64
	if err := d.pool.QueryRow(ctx, `
INSERT INTO web_article (site_id, category, name, title, locked, created_at, updated_at, media_name)
VALUES ($1, $2, $3, $4, false, now(), now(), $5) RETURNING id`, siteID, category, name, "T "+name, name).Scan(&id); err != nil {
		t.Fatalf("insert article err = %v", err)
	}
	t.Cleanup(func() { d.pool.Exec(context.Background(), `DELETE FROM web_article WHERE id = $1`, id) })
	return id
}

func TestWorksLiveOnlyInUniverses(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := seedSiteID(t, d)
	cat := fmt.Sprintf("world-%d", time.Now().UnixNano()%1e9)
	uid, err := d.CreateUniverse(ctx, site, cat, "测试世界", "简介", nil)
	if err != nil {
		t.Fatalf("CreateUniverse() err = %v", err)
	}
	t.Cleanup(func() {
		d.pool.Exec(context.Background(), `DELETE FROM magnetar_universe WHERE id = $1`, uid)
		d.pool.Exec(context.Background(), `DELETE FROM web_category WHERE site_id = $1 AND name = $2`, site, cat)
	})
	if _, err := d.CreateUniverse(ctx, site, cat, "again", "", nil); !errors.Is(err, ErrUniverseTaken) {
		t.Errorf("second CreateUniverse() err = %v, want ErrUniverseTaken", err)
	}

	outside := worksArticle(t, d, site, "_default")
	if err := d.SaveWork(ctx, Work{ArticleID: outside, Kind: "story", Status: "published"}); !errors.Is(err, ErrNotInUniverse) {
		t.Errorf("SaveWork(outside) err = %v, want ErrNotInUniverse", err)
	}

	one, two := worksArticle(t, d, site, cat), worksArticle(t, d, site, cat)
	for _, id := range []int64{one, two} {
		if err := d.SaveWork(ctx, Work{ArticleID: id, Kind: "chapter", Status: "published", WordCount: 1200}); err != nil {
			t.Fatalf("SaveWork() err = %v", err)
		}
	}
	sid, err := d.CreateSeries(ctx, site, uid, nil, "连载", "", "ongoing")
	if err != nil {
		t.Fatalf("CreateSeries() err = %v", err)
	}
	if err := d.SetSeriesEntries(ctx, sid, []int64{two, one}); err != nil {
		t.Fatalf("SetSeriesEntries() err = %v", err)
	}
	if err := d.SetSeriesEntries(ctx, sid, []int64{one, outside}); err == nil {
		t.Errorf("SetSeriesEntries(with outside page) err = nil, want an error")
	}
	place, err := d.WorkPlace(ctx, one)
	if err != nil {
		t.Fatalf("WorkPlace() err = %v", err)
	}
	if place.Universe.ID != uid || place.Series == nil || place.Series.ID != sid ||
		place.Chapters != 2 || place.Prev == nil || place.Prev.ArticleID != two || place.Next != nil {
		t.Errorf("WorkPlace() = %+v, want chapter 2 of 2 after %d", place, two)
	}
	if place.Work.PublishedAt == nil || place.Work.WordCount != 1200 {
		t.Errorf("work = %+v, want published with 1200 words", place.Work)
	}

	// Moving the page out of the universe stops it being a work.
	if _, err := d.pool.Exec(ctx, `UPDATE web_article SET category = '_default' WHERE id = $1`, two); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WorkPlace(ctx, two); !errors.Is(err, ErrNotFound) {
		t.Errorf("WorkPlace(moved out) err = %v, want ErrNotFound", err)
	}

	a := scratchUser(t, d, fmt.Sprintf("wa%d", time.Now().UnixNano()%1e9))
	b := scratchUser(t, d, fmt.Sprintf("wb%d", time.Now().UnixNano()%1e9))
	if err := d.SetAuthorFollow(ctx, a, a, true); !errors.Is(err, ErrFollowYourself) {
		t.Errorf("self follow err = %v", err)
	}
	if err := d.SetSeriesFollow(ctx, a, sid, true); err != nil {
		t.Fatal(err)
	}
	if err := d.SetAuthorFollow(ctx, b, a, true); err != nil {
		t.Fatal(err)
	}
	st, err := d.SeriesFollowState(ctx, sid, a)
	if err != nil || st.Followers != 1 || !st.Following {
		t.Errorf("SeriesFollowState() = %+v, %v", st, err)
	}
	who, err := d.UpdateAudience(ctx, sid, []int64{a})
	if err != nil || len(who) != 2 {
		t.Errorf("UpdateAudience() = %v, %v, want both accounts", who, err)
	}
}
