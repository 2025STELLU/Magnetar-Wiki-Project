package archive

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/bodgit/sevenzip"
)

const MaxLayoutSource = 2 << 20
const maxLayoutHistory = 16 << 20

// LayoutHistory selects only the two layout pages. The helper reads no users,
// attachments or forum. ImportRevision supports text, number, timestamp and
// commentary; historical tag/rename details are not contained in this export.
func (a *Archive) LayoutHistory(slug string) ([]db.LayoutStagePage, error) {
	pages, err := a.Pages(slug)
	if err != nil {
		return nil, err
	}
	var result []db.LayoutStagePage
	for _, ref := range []string{"major", "nav:side"} {
		var page *Page
		for i := range pages {
			if wikidot.Normalize(pages[i].Name) == ref {
				if page != nil {
					return nil, fmt.Errorf("ambiguous page name %q in backup", ref)
				}
				page = &pages[i]
			}
		}
		if page == nil {
			return nil, fmt.Errorf("backup must include %q with history", ref)
		}
		path := a.sourcePath(slug, page.Stem)
		root := a.sites[slug]
		sources, err := layoutHistorySources(root, path, page.Revisions)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		revs := page.Revisions
		sort.Slice(revs, func(i, j int) bool { return revs[i].Number < revs[j].Number })
		category, name := wikidot.Split(ref)
		p := db.ImportArticle{Category: category, Name: name, Title: page.Title, Locked: page.Locked,
			CreatedAt: time.Unix(revs[0].Stamp, 0).UTC(), UpdatedAt: time.Unix(revs[len(revs)-1].Stamp, 0).UTC()}
		var lastSourceAt int64
		for i, r := range revs {
			if r.Number < 0 || r.Stamp <= 0 || (i > 0 && (r.Number == revs[i-1].Number || r.Stamp < revs[i-1].Stamp)) {
				return nil, fmt.Errorf("%s: invalid or repeated revision %d", ref, r.Number)
			}
			w := db.ImportRevision{Number: r.Number, At: time.Unix(r.Stamp, 0).UTC(), Comment: r.Comment, IsNew: r.IsNew()}
			if r.HasSource() {
				source, ok := sources[r.Number]
				if !ok {
					return nil, fmt.Errorf("%s: missing source for revision %d", ref, r.Number)
				}
				if lastSourceAt == r.Stamp {
					// LatestSource currently orders by timestamp, not by rev number.
					return nil, fmt.Errorf("%s: ambiguous same-second source revisions; stage raw snapshots instead", ref)
				}
				lastSourceAt = r.Stamp
				w.Source, p.Indexed = &source, source
			}
			p.Revisions = append(p.Revisions, w)
		}
		result = append(result, db.LayoutStagePage{Ref: ref, Article: p, ArchiveHistory: true})
	}
	return result, nil
}

func layoutHistorySources(root, path string, revisions []Revision) (map[int]string, error) {
	// Never follow a source archive outside the selected site directory.
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(base, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return nil, fmt.Errorf("source archive points outside its site directory")
	}
	stat, err := os.Stat(real)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxLayoutHistory {
		return nil, fmt.Errorf("source archive must be a regular file up to %d bytes", maxLayoutHistory)
	}
	wanted := make(map[string]int)
	for _, rev := range revisions {
		if rev.HasSource() {
			wanted[strconv.Itoa(rev.Number)+".txt"] = rev.Number
		}
	}
	f, err := sevenzip.OpenReader(real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	total := uint64(0)
	out := make(map[int]string, len(wanted))
	for _, entry := range f.File {
		total += entry.UncompressedSize
		if entry.UncompressedSize > maxLayoutHistory || total > maxLayoutHistory {
			return nil, fmt.Errorf("unpacked history exceeds %d bytes", maxLayoutHistory)
		}
	}
	for _, entry := range f.File {
		n, ok := wanted[strings.ToLower(entry.Name)]
		if !ok {
			continue
		}
		if _, duplicate := out[n]; duplicate || entry.UncompressedSize > MaxLayoutSource {
			return nil, fmt.Errorf("oversized or duplicate source revision %d", n)
		}
		rc, err := entry.Open()
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(rc, MaxLayoutSource+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if len(body) > MaxLayoutSource || !utf8.Valid(body) || strings.IndexByte(string(body), 0) >= 0 {
			return nil, fmt.Errorf("invalid UTF-8 text in revision %d", n)
		}
		out[n] = string(body)
	}
	return out, nil
}
