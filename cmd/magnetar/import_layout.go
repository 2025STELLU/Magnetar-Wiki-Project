package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/archive"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
)

var (
	layoutCSS      = regexp.MustCompile(`(?im)^\s*\[\[module\s+css(?:\s[^\]\r\n]*)?\]\]`)
	layoutCloseCSS = regexp.MustCompile(`(?im)^\s*\[\[/module\]\]`)
	layoutSide     = regexp.MustCompile(`(?i)\[\[div\s+[^\]\r\n]*\bside-block\b`)
	layoutHash     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func isLayoutLoopbackDSN(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgresql" && u.Scheme != "postgres") || u.Port() == "" {
		return false
	}
	if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.IsLoopback() || u.Opaque != "" || u.Path == "" || u.Path == "/" || u.Fragment != "" {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(q) == 1 && len(q["sslmode"]) == 1 && q.Get("sslmode") == "disable"
}

func layoutSnapshot(file, ref string, stamp time.Time) (db.LayoutStagePage, error) {
	stat, err := os.Lstat(file)
	if err != nil {
		return db.LayoutStagePage{}, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > archive.MaxLayoutSource {
		return db.LayoutStagePage{}, fmt.Errorf("%s must be a regular text file up to %d bytes", ref, archive.MaxLayoutSource)
	}
	f, err := os.Open(file)
	if err != nil {
		return db.LayoutStagePage{}, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, archive.MaxLayoutSource+1))
	if err != nil {
		return db.LayoutStagePage{}, err
	}
	if len(body) > archive.MaxLayoutSource || !utf8.Valid(body) || strings.IndexByte(string(body), 0) >= 0 {
		return db.LayoutStagePage{}, fmt.Errorf("%s must be UTF-8 wikitext up to %d bytes", ref, archive.MaxLayoutSource)
	}
	source := string(body)
	cat, name := wikidot.Split(ref)
	title := map[string]string{"major": "Major", "nav:side": "Side navigation"}[ref]
	return db.LayoutStagePage{Ref: ref, Article: db.ImportArticle{
		Category: cat, Name: name, Title: title, CreatedAt: stamp, UpdatedAt: stamp, Indexed: source,
		Revisions: []db.ImportRevision{{Number: 0, IsNew: true, At: stamp, Source: &source, Comment: "Authorized Wikidot source snapshot"}},
	}}, nil
}

func importLayoutCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("import-layout", flag.ContinueOnError)
	fs.SetOutput(out)
	major := fs.String("major", "", "authorized Wikidot /major source text file")
	side := fs.String("nav", "", "authorized Wikidot nav:side source text file")
	backup := fs.String("archive", "", "unpacked, owner-authorized wikitCLI export")
	from := fs.String("from", "", "site directory slug in a multi-site archive")
	database := fs.String("database", "", "explicit disposable localhost PostgreSQL URL (no environment default)")
	slug := fs.String("site", "", "exact disposable target site slug; must end with -stage")
	host := fs.String("domain", "", "exact disposable target domain; must end with .test or .localhost")
	expectMajor := fs.String("expect-major", "", "current staging source SHA-256 (or missing)")
	expectSide := fs.String("expect-nav", "", "current staging source SHA-256 (or missing)")
	apply := fs.Bool("apply", false, "write both pages to the disposable site; default is dry run")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 || (*backup == "" && (*major == "" || *side == "" || *from != "")) ||
		(*backup != "" && (*major != "" || *side != "" || *expectMajor != "" || *expectSide != "")) {
		return errors.New("provide either -major and -nav, or -archive with optional -from")
	}
	for _, hash := range []string{*expectMajor, *expectSide} {
		if hash != "" && hash != db.LayoutMissing && !layoutHash.MatchString(hash) {
			return errors.New("expected source must be a lowercase SHA-256 or missing")
		}
	}
	if *database == "" {
		if *apply || *slug != "" || *host != "" || *expectMajor != "" || *expectSide != "" {
			return errors.New("target preflight or apply requires explicit -database, -site and -domain")
		}
	} else if !isLayoutLoopbackDSN(*database) || !strings.HasSuffix(*slug, "-stage") || !db.IsLayoutStageDomain(*host) {
		return errors.New("only an explicit disposable loopback PostgreSQL URL and -stage site with .test/.localhost domain are allowed")
	}
	var pages []db.LayoutStagePage
	if *backup != "" {
		a, err := archive.Open(*backup)
		if err != nil {
			return err
		}
		origin := *from
		if origin == "" {
			if slugs := a.Sites(); len(slugs) == 1 {
				origin = slugs[0]
			} else {
				return errors.New("choose a site with -from")
			}
		}
		pages, err = a.LayoutHistory(origin)
		if err != nil {
			return err
		}
	} else {
		at := time.Now().UTC()
		for i, ref := range []string{"major", "nav:side"} {
			p, err := layoutSnapshot([]string{*major, *side}[i], ref, at)
			if err != nil {
				return err
			}
			p.ExpectedHash = []string{*expectMajor, *expectSide}[i]
			pages = append(pages, p)
		}
	}
	// These markers are a smoke check, not a parser or sandbox. Do not publish
	// unreviewed CSS/includes or download the resources they reference.
	src := strings.TrimPrefix(pages[0].Article.Indexed, "\uFEFF")
	if !layoutCSS.MatchString(src) || !layoutCloseCSS.MatchString(src) {
		return errors.New("major is missing the page-level [[module CSS]] block")
	}
	if !layoutSide.MatchString(pages[1].Article.Indexed) {
		return errors.New("nav:side is missing the [[div ... side-block ...]] source structure")
	}
	for _, page := range pages {
		fmt.Fprintf(out, "%s  source_sha256=%s  bytes=%d  revisions=%d\n", page.Ref,
			db.LayoutSourceDigest(page.Article.Indexed), len(page.Article.Indexed), len(page.Article.Revisions))
	}
	if *database == "" {
		fmt.Fprintln(out, "Dry run: only authorized input inspected; no database connected.")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if os.Getenv("PGSERVICE") != "" {
		return errors.New("unset PGSERVICE before connecting to the explicitly named staging database")
	}
	d, err := db.Open(ctx, *database)
	if err != nil {
		return errors.New("cannot connect to the staging database; check local host, port, user and password")
	}
	defer d.Close()
	current, err := d.SiteBySlug(ctx, *slug)
	if err != nil {
		return err
	}
	if current.Domain != *host {
		return errors.New("the target site domain must exactly match -domain")
	}
	result, err := d.StageLayout(ctx, current.ID, current.Domain, pages, *apply)
	if err != nil {
		return err
	}
	for _, r := range result {
		fmt.Fprintf(out, "%s  %s  current_sha256=%s\n", r.Ref, r.Action, r.CurrentHash)
	}
	if !*apply {
		fmt.Fprintln(out, "Dry run: no rows written.")
	}
	return nil
}
