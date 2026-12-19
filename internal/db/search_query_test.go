package db

import (
	"strings"
	"testing"
	"time"
)

func TestSearchQueryTermsPagingAndLiteralEscapes(t *testing.T) {
	at := time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)
	filter := SearchFilter{SiteID: 9, Words: []string{"two", `100%_\\`}, From: &at}
	sql, args := filter.SelectSQL(20, 21)
	if got := strings.Count(sql, "si.content_plaintext ILIKE"); got != 2 {
		t.Fatalf("search term predicates = %d, want 2; SQL: %s", got, sql)
	}
	if !strings.Contains(sql, "ORDER BY a.created_at DESC, a.id DESC") || !strings.Contains(sql, "LIMIT ") || !strings.Contains(sql, "OFFSET ") {
		t.Fatalf("search ordering/paging missing: %s", sql)
	}
	want := []any{int64(9), at, "%two%", `%100\%\_\\\\%`, 21, 20}
	if len(args) != len(want) {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("args[%d] = %#v, want %#v", i, args[i], want[i])
		}
	}
}
