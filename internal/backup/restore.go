package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/migrate"
)

type RestoreOptions struct {
	DSN    string
	Files  string
	Force  bool
	Report func(string)
}

type RestoreResult struct {
	Manifest    Manifest
	Rows        int64
	FilesPut    int
	MigratedUp  []string
	FilesMoved  bool
	ReplacedDir string
}

var ErrNotEmpty = errors.New("the database already holds data")

const sandboxQuotaTable = "magnetar_sandbox_quota"

// The migrations fill these before anyone uses the database, so rows in them
// alone leave nothing to replace or keep. Mutable sandbox quotas need
// the factory-default comparison below.
var seeded = map[string]bool{
	sandboxQuotaTable:      true,
	"auth_permission":      true,
	"django_content_type":  true,
	"magnetar_update":      true,
	"web_role":             true,
	"web_role_permissions": true,
	"web_rolecategory":     true,
	"web_theme":            true,
}

func Ready(ctx context.Context, dsn string, force bool) (holdsData bool, err error) {
	return ReadyForManifest(ctx, Manifest{}, RestoreOptions{DSN: dsn, Force: force})
}

// ReadyForManifest lets the CLI reject an unsafe target before it tries to
// make a safety backup. Restore repeats the checks with the verified manifest.
func ReadyForManifest(ctx context.Context, m Manifest, opts RestoreOptions) (bool, error) {
	conn, err := pgx.Connect(ctx, opts.DSN)
	if err != nil {
		return false, fmt.Errorf("connect to restore: %w", err)
	}
	defer conn.Close(ctx)
	return readyToRestore(ctx, conn, m, opts)
}

func Restore(ctx context.Context, name string, opts RestoreOptions) (RestoreResult, error) {
	var out RestoreResult

	report(opts.Report, "checking the backup")
	check, err := Verify(name)
	if err != nil {
		return out, err
	}
	if !check.OK() {
		return out, fmt.Errorf("the backup did not pass its check, so nothing was changed:\n  %s",
			strings.Join(check.Problems, "\n  "))
	}
	m := check.Manifest
	out.Manifest = m

	conn, err := pgx.Connect(ctx, opts.DSN)
	if err != nil {
		return out, fmt.Errorf("connect to restore: %w", err)
	}
	defer conn.Close(ctx)

	if _, err := readyToRestore(ctx, conn, m, opts); err != nil {
		return out, err
	}

	if m.Site != "" && m.Files.Included && opts.Files != "" {
		// A fresh data directory may not exist yet. Make sure both the
		// destination and staging area are usable before touching the schema.
		if err := os.MkdirAll(opts.Files, 0o755); err != nil {
			return out, err
		}
		side := filepath.Dir(opts.Files)
		if !canCreateIn(opts.Files) || (!canCreateIn(side) && !canCreateIn(filepath.Join(side, "backups"))) {
			return out, fmt.Errorf("cannot write the restored site files in %s", opts.Files)
		}
	}

	report(opts.Report, "rebuilding the schema")
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	if err := db.ResetSchema(ctx, tx); err != nil {
		return out, err
	}
	if err := migrate.ApplyInto(ctx, tx, m.Migrations); err != nil {
		return out, err
	}
	// The baseline seeds permissions, content types and the built-in roles, and
	// the backup carries its own copy of all of them.
	if err := emptyEverything(ctx, tx, m.Site != ""); err != nil {
		return out, err
	}
	keys, err := db.LiftForeignKeys(ctx, tx)
	if err != nil {
		return out, err
	}

	rows, err := loadTables(ctx, tx, name, m, opts.Report)
	if err != nil {
		return out, err
	}
	out.Rows = rows

	report(opts.Report, "checking the references")
	if err := db.RestoreForeignKeys(ctx, tx, keys); err != nil {
		return out, err
	}
	if err := db.ResetIdentities(ctx, tx, named(m)); err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, fmt.Errorf("commit the restore: %w", err)
	}

	// The rest of the migrations run only once the data is in, so a backup
	// taken by an older build comes forward instead of being refused.
	out.MigratedUp, err = catchUp(ctx, opts.DSN, m)
	if err != nil {
		return out, err
	}

	if m.Files.Included && opts.Files != "" {
		report(opts.Report, "putting the files back")
		if err := restoreFiles(name, opts.Files, m, &out); err != nil {
			return out, err
		}
	}
	return out, nil
}

func emptyEverything(ctx context.Context, tx pgx.Tx, oneSite bool) error {
	tables, err := db.BackupTables(ctx, tx.Conn())
	if err != nil {
		return err
	}
	if oneSite {
		// The archive leaves these behind. Keep the values just seeded by the
		// migrations rather than importing another operator's quotas.
		tables = slices.DeleteFunc(tables, func(name string) bool { return name == sandboxQuotaTable })
	}
	return db.TruncateAll(ctx, tx, tables)
}

func named(m Manifest) map[string]bool {
	out := make(map[string]bool, len(m.Tables))
	for name := range m.Tables {
		out[name] = true
	}
	return out
}

func readyToRestore(ctx context.Context, conn *pgx.Conn, m Manifest, opts RestoreOptions) (bool, error) {
	others, err := db.OtherConnections(ctx, conn)
	if err != nil {
		return false, err
	}
	if others > 0 {
		return false, fmt.Errorf("%d other connections are using this database; stop magnetar before restoring", others)
	}
	tables, err := db.BackupTables(ctx, conn)
	if err != nil {
		return false, err
	}
	var used []string
	for _, name := range tables {
		if !seeded[name] {
			used = append(used, name)
		}
	}
	full, err := db.NonEmptyTables(ctx, conn, used)
	if err != nil {
		return false, err
	}
	if slices.Contains(tables, sandboxQuotaTable) {
		// Migration 0037 starts with these ten rows. The level constraint
		// and primary key make the ordered array an exact comparison;
		// changed quotas, including missing rows, are operator data.
		var changed bool
		err := conn.QueryRow(ctx, `SELECT array_agg(pages ORDER BY level)
			IS DISTINCT FROM ARRAY[2,3,5,8,8,12,12,20,20,20] FROM magnetar_sandbox_quota`).Scan(&changed)
		if err != nil {
			return false, fmt.Errorf("check whether sandbox quotas are still at their defaults: %w", err)
		}
		if changed {
			full = append(full, sandboxQuotaTable)
		}
	}
	// A site archive is not a merge: rebuilding the schema would remove
	// every other wiki. Force is only valid for whole-instance backups.
	if m.Site != "" {
		if len(full) > 0 {
			return true, fmt.Errorf("%w; restore a single site into a separate empty database, even with -force", ErrNotEmpty)
		}
		if m.Files.Included && opts.Files != "" {
			if err := emptySiteTarget(opts.Files); err != nil {
				return false, err
			}
		}
	}
	if len(full) > 0 && !opts.Force {
		return true, fmt.Errorf("%w (%s and %d more tables); run again with -force to replace it",
			ErrNotEmpty, full[0], len(full)-1)
	}
	return len(full) > 0, nil
}

// The files tree can be shared by an installation even when the caller
// selected a different database. Check before changing either destination.
func emptySiteTarget(root string) error {
	dir, err := os.Open(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	_, err = dir.Readdirnames(1)
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("restore a single site into a separate empty files directory, even with -force")
}

func loadTables(ctx context.Context, tx pgx.Tx, name string, m Manifest, out func(string)) (int64, error) {
	// Foreign keys are temporarily off, but the universe checks intentionally
	// remain on. They look up web_site and web_article during COPY, so hold
	// their input until the regular tables are in (even in older archives).
	universeOrder := []string{"magnetar_work", "magnetar_series", "magnetar_series_entry"}
	deferred := staging{paths: map[string]string{}}
	defer deferred.remove()
	file, err := os.Open(name)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	zip, err := gzip.NewReader(file)
	if err != nil {
		return 0, err
	}
	defer zip.Close()

	var total int64
	done := 0
	load := func(r io.Reader, table string) error {
		done++
		report(out, fmt.Sprintf("[%d/%d] %s", done, len(m.Tables), table))
		rows, err := db.CopyIn(ctx, tx, r, table)
		total += rows
		return err
	}
	tr := tar.NewReader(zip)
	for {
		head, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return total, err
		}
		if !strings.HasPrefix(head.Name, dataDir+"/") {
			if _, err := io.Copy(io.Discard, tr); err != nil {
				return total, err
			}
			continue
		}
		table := strings.TrimSuffix(path.Base(head.Name), dataSuffix)
		if head.Size > 0 && slices.Contains(universeOrder, table) {
			if deferred.paths[table] != "" {
				return total, fmt.Errorf("duplicate data for %s", table)
			}
			spool, err := os.CreateTemp("", "pwbak-restore-*")
			if err != nil {
				return total, fmt.Errorf("stage %s for restore: %w", table, err)
			}
			deferred.paths[table] = spool.Name()
			_, err = io.Copy(spool, tr)
			if err := errors.Join(err, spool.Close()); err != nil {
				return total, fmt.Errorf("stage %s for restore: %w", table, err)
			}
			continue
		}
		if err := load(tr, table); err != nil {
			return total, err
		}
	}
	for _, table := range universeOrder {
		at := deferred.paths[table]
		if at == "" {
			continue
		}
		f, err := os.Open(at)
		if err != nil {
			return total, fmt.Errorf("read staged data for %s: %w", table, err)
		}
		err = load(f, table)
		if err := errors.Join(err, f.Close()); err != nil {
			return total, err
		}
	}
	return total, nil
}

func catchUp(ctx context.Context, dsn string, m Manifest) ([]string, error) {
	if len(m.Migrations) == len(migrate.Names()) {
		return nil, nil
	}
	result, err := migrate.Run(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("bring the schema up to this build: %w", err)
	}
	return result.Applied, nil
}

// The files land beside the real directory and only swap in once every one of
// them is written, so an interrupted restore leaves the old tree alone.
func restoreFiles(archive, root string, m Manifest, out *RestoreResult) error {
	side := filepath.Dir(root)
	inPlace := !canCreateIn(side)
	if inPlace {
		side = filepath.Join(side, "backups")
		if !canCreateIn(side) {
			return fmt.Errorf("neither %s nor %s can take the restored files", filepath.Dir(root), side)
		}
	}
	staging := filepath.Join(side, filepath.Base(root)+".restoring")
	if m.Site != "" {
		// Never clear old staging or retirement directories on a site import.
		tmp, err := os.MkdirTemp(side, filepath.Base(root)+".restoring-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		staging = tmp
	} else if err := os.RemoveAll(staging); err != nil {
		return err
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()

	zip, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer zip.Close()

	tr := tar.NewReader(zip)
	for {
		head, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if !strings.HasPrefix(head.Name, filesDir+"/") {
			if _, err := io.Copy(io.Discard, tr); err != nil {
				return err
			}
			continue
		}
		rel := strings.TrimPrefix(head.Name, filesDir+"/")
		to, err := safeJoin(staging, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		written, err := os.Create(to)
		if err != nil {
			return err
		}
		if _, err := io.Copy(written, tr); err != nil {
			written.Close()
			return err
		}
		if err := written.Close(); err != nil {
			return err
		}
		out.FilesPut++
	}

	if m.Site != "" {
		if err := emptySiteTarget(root); err != nil {
			return err
		}
		if err := moveEntries(staging, root); err != nil {
			return err
		}
		out.FilesMoved = true
		return nil
	}
	retired := filepath.Join(side, filepath.Base(root)+".replaced")
	if err := os.RemoveAll(retired); err != nil {
		return err
	}
	if inPlace {
		if err := moveEntries(root, retired); err != nil {
			return err
		}
		out.ReplacedDir = retired
		if err := moveEntries(staging, root); err != nil {
			return err
		}
		out.FilesMoved = true
		return os.RemoveAll(staging)
	}
	if _, err := os.Stat(root); err == nil {
		if err := os.Rename(root, retired); err != nil {
			return err
		}
		out.ReplacedDir = retired
	}
	if err := os.Rename(staging, root); err != nil {
		return err
	}
	out.FilesMoved = true
	return nil
}

func safeJoin(root, rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("the archive names %q, which points outside the files directory", rel)
	}
	return filepath.Join(root, clean), nil
}

func canCreateIn(dir string) bool {
	probe, err := os.CreateTemp(dir, ".magnetar-probe-*")
	if err != nil {
		return false
	}
	probe.Close()
	os.Remove(probe.Name())
	return true
}

func moveEntries(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Rename(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
