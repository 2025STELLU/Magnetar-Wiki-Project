// Package static serves the frontend asset bundle.
package static

import (
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
)

const (
	Prefix = "/-/static/"
	// cacheControl is for a request without the content digest Assets.URL
	// appends, or with a stale one: the file may still change under that URL.
	cacheControl = "max-age=60, public"
	// immutableCache is for a request whose ?v= matches the file it gets. A
	// new build changes the digest and so the URL, so the browser never has to
	// ask again.
	immutableCache = "public, max-age=31536000, immutable"
	// chunkDir holds the code-split pieces the bundler names by content hash.
	chunkDir = "chunks/"
	// Below this size compressing costs more than it saves.
	minCompressSize = 1024
)

type Handler struct {
	fsys fs.FS
	next http.Handler

	mu    sync.Mutex
	files map[string]*file
}

// file is one bundle file with everything a response needs worked out once.
// The bundle is immutable for the life of the process, so hashing and
// compressing per request would only burn CPU.
type file struct {
	data    []byte
	etag    string
	version string
	ctype   string

	once sync.Once
	gz   []byte
	br   []byte
}

var _ http.Handler = (*Handler)(nil)

// New serves what fsys carries and hands everything else to next. A nil fsys
// hands over every request, which is the state before the bundle is built into
// the binary.
func New(fsys fs.FS, next http.Handler) *Handler {
	return &Handler{fsys: fsys, next: next, files: make(map[string]*file)}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := h.lookup(r)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	f, err := h.load(name)
	if err != nil {
		h.next.ServeHTTP(w, r)
		return
	}

	hdr := w.Header()
	hdr.Set("Content-Type", f.ctype)
	// Chunks carry their content hash in the file name, so the name alone
	// pins the bytes.
	if v := r.URL.Query().Get("v"); (v != "" && v == f.version) || strings.HasPrefix(name, chunkDir) {
		hdr.Set("Cache-Control", immutableCache)
	} else {
		hdr.Set("Cache-Control", cacheControl)
	}
	// Pages on media_domain load these from the other origin, so the bundle has
	// to be readable cross-origin.
	hdr.Set("Access-Control-Allow-Origin", "*")

	body := f.data
	etag := f.etag
	// A range request gets the plain bytes so offsets mean what they say.
	if len(f.data) >= minCompressSize && r.Header.Get("Range") == "" && compressible(f.ctype) {
		hdr.Add("Vary", "Accept-Encoding")
		f.once.Do(f.compress)
		accept := r.Header.Get("Accept-Encoding")
		switch {
		case f.br != nil && acceptsEncoding(accept, "br"):
			body, etag = f.br, strings.TrimSuffix(f.etag, `"`)+`-br"`
			hdr.Set("Content-Encoding", "br")
		case f.gz != nil && acceptsEncoding(accept, "gzip"):
			body, etag = f.gz, strings.TrimSuffix(f.etag, `"`)+`-gz"`
			hdr.Set("Content-Encoding", "gzip")
		}
	}
	hdr.Set("ETag", etag)

	// The zero time keeps Last-Modified out: an embedded file has no mtime,
	// and a made-up one would change on every build.
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}

func (h *Handler) load(name string) (*file, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f, ok := h.files[name]; ok {
		return f, nil
	}
	data, err := fs.ReadFile(h.fsys, name)
	if err != nil {
		return nil, err
	}
	f := &file{data: data, etag: etag(data), version: digest(data), ctype: contentType(name)}
	h.files[name] = f
	return f, nil
}

func (f *file) compress() {
	var gz bytes.Buffer
	if zw, err := gzip.NewWriterLevel(&gz, gzip.BestCompression); err == nil {
		if _, err := zw.Write(f.data); err == nil && zw.Close() == nil && gz.Len() < len(f.data) {
			f.gz = gz.Bytes()
		}
	}
	var br bytes.Buffer
	bw := brotli.NewWriterLevel(&br, brotli.BestCompression)
	if _, err := bw.Write(f.data); err == nil && bw.Close() == nil && br.Len() < len(f.data) {
		f.br = br.Bytes()
	}
}

func (h *Handler) lookup(r *http.Request) (string, bool) {
	if h.fsys == nil {
		return "", false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return "", false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, Prefix)
	if !ok {
		return "", false
	}
	name := path.Clean(rest)
	// fstest.MapFS and os.DirFS both reject these on their own, so this guard
	// is here for whatever fs.FS the bundle ends up being served from.
	if !fs.ValidPath(name) || name == "." {
		return "", false
	}
	info, err := fs.Stat(h.fsys, name)
	if err != nil || info.IsDir() {
		return "", false
	}
	return name, true
}

// contentType leans on the extension alone. Sniffing would let an uploaded
// file decide its own type, and everything under this prefix is a build
// artifact whose extension is trustworthy.
func contentType(name string) string {
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

func compressible(ctype string) bool {
	base, _, _ := strings.Cut(ctype, ";")
	switch {
	case strings.HasPrefix(base, "text/"),
		base == "application/javascript", base == "text/javascript",
		base == "application/json", base == "image/svg+xml",
		strings.HasSuffix(base, "+json"), strings.HasSuffix(base, "+xml"),
		base == "application/wasm", base == "font/ttf", base == "font/otf",
		base == "application/vnd.ms-fontobject":
		return true
	}
	return false
}

// acceptsEncoding reads one coding out of Accept-Encoding, honouring q=0.
func acceptsEncoding(header, coding string) bool {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), coding) {
			continue
		}
		params = strings.ReplaceAll(params, " ", "")
		return params != "q=0" && params != "q=0.0" && params != "q=0.00" && params != "q=0.000"
	}
	return false
}

// etag hashes the content rather than reading a timestamp: the bundle ships
// inside the binary, where every file has the same zero mtime.
func etag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// digest is the cache buster Assets.URL puts in ?v=.
func digest(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])[:8]
}
