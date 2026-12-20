// Command benchseed fills a development site with pages shaped like real wiki
// articles (headings, tables, collapsibles, footnotes, an included component
// and a rating module), so render performance can be measured against
// something closer to production than the seed pages.
//
//	go run ./tools/benchseed -database "host=/tmp user=postgres dbname=postgres" -pages 200
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

func main() {
	dsn := flag.String("database", "", "PostgreSQL connection string")
	site := flag.String("site", "test", "slug of the site to write into")
	pages := flag.Int("pages", 200, "how many article pages to write")
	flag.Parse()

	ctx := context.Background()
	conn, err := db.Open(ctx, *dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	s, err := conn.SiteBySlug(ctx, *site)
	if err != nil {
		log.Fatal(err)
	}

	put(ctx, conn, s.ID, "component", "infobox", "Infobox", infobox)
	for i := 1; i <= *pages; i++ {
		put(ctx, conn, s.ID, "_default", fmt.Sprintf("article-%d", i), fmt.Sprintf("测试条目 %d", i), article(i, *pages))
	}
	fmt.Printf("wrote %d pages into %s\n", *pages+1, *site)
}

func put(ctx context.Context, conn *db.DB, siteID int64, category, name, title, source string) {
	full := name
	if category != "_default" {
		full = category + ":" + name
	}
	if _, err := conn.ArticleByName(ctx, siteID, full); err == nil {
		return
	} else if !errors.Is(err, db.ErrNotFound) {
		log.Fatal(err)
	}
	id, err := conn.CreateArticle(ctx, siteID, category, name, title, nil, time.Now())
	if err != nil {
		log.Fatal(err)
	}
	if _, err := conn.CreateArticleVersion(ctx, db.VersionWrite{
		ArticleID: id, Source: source, Kind: db.LogNew, At: time.Now(), Title: title,
	}); err != nil {
		log.Fatal(err)
	}
}

const infobox = `[[div class="infobox"]]
++ {$title}
||~ 属性 ||~ 值 ||
|| 等级 || {$class} ||
|| 编号 || {$id} ||
[[/div]]`

func article(i, total int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[[include :test:component:infobox title=条目 %d | class=Euclid | id=%04d]]\n\n", i, i)
	b.WriteString("[[module Rate]]\n\n")
	b.WriteString("[[toc]]\n\n")
	for s := 1; s <= 6; s++ {
		fmt.Fprintf(&b, "+ 第 %d 节\n\n", s)
		for p := 0; p < 4; p++ {
			fmt.Fprintf(&b, "这是第 %d 节的第 %d 段。**粗体**、//斜体//、__下划线__ 和 --删除线-- 混排，"+
				"并链接到 [[[article-%d|另一条目]]] 与 [[[article-%d]]]。[[footnote]]脚注 %d-%d[[/footnote]]\n\n",
				s, p, (i+s)%total+1, (i*7+p)%total+1, s, p)
		}
		b.WriteString("[[collapsible show=\"+ 展开附录\" hide=\"- 收起附录\"]]\n")
		b.WriteString("||~ 列 A ||~ 列 B ||~ 列 C ||\n")
		for r := 0; r < 6; r++ {
			fmt.Fprintf(&b, "|| %d || %d || %d ||\n", r, r*r, r*r*r)
		}
		b.WriteString("[[/collapsible]]\n\n")
		b.WriteString("* 列表项一\n* 列表项二\n * 嵌套项\n\n")
		b.WriteString("[[code type=\"go\"]]\nfunc main() { println(\"magnetar\") }\n[[/code]]\n\n")
	}
	b.WriteString("[[footnoteblock]]\n")
	return b.String()
}
