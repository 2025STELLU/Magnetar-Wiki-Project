// Package iconupload validates and stores public site and role images.
package iconupload

import (
	"bytes"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/paths"
)

type Kind uint8

const (
	Site Kind = iota
	Role
	MaxBytes = 2 << 20
)

var (
	ErrType = errors.New("unsupported icon image")
	ErrSize = errors.New("icon image exceeds 2 MiB")
)

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".ico": "image/x-icon",
}

// Store creates a unique filename in the existing icon directories. The
// supplied filename is only used for identifying a supported extension.
func Store(root string, hdr *multipart.FileHeader, kind Kind) (string, error) {
	if hdr == nil || hdr.Size == 0 {
		return "", ErrType
	}
	if hdr.Size > MaxBytes {
		return "", ErrSize
	}
	src, err := hdr.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()
	body, err := io.ReadAll(io.LimitReader(src, MaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > MaxBytes {
		return "", ErrSize
	}

	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	dir := "sites"
	if kind == Role {
		dir = "roles"
	}
	if ext == ".svg" {
		if !safeSVG(body) {
			return "", ErrType
		}
	} else if mt := imageTypes[ext]; kind == Role || mt == "" || http.DetectContentType(body) != mt {
		return "", ErrType
	}

	name := path.Join("-", dir, "icon-"+rand.Text()+ext)
	full, err := paths.Resolve(root, name)
	if err != nil {
		return "", err
	}
	jail := paths.In(root)
	if err := jail.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	dst, err := jail.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	_, err = dst.Write(body)
	if err := errors.Join(err, dst.Close()); err != nil {
		_ = jail.Remove(full)
		return "", fmt.Errorf("write icon file: %w", err)
	}
	return name, nil
}

// Discard removes only an upload just created by this request, not an old
// named icon which may be referenced by another record.
func Discard(root, name string) {
	if name == "" {
		return
	}
	if full, err := paths.Resolve(root, name); err == nil {
		_ = paths.In(root).Remove(full)
	}
}

var svgElements = words("svg g defs title desc path line polyline polygon circle ellipse rect linearGradient radialGradient stop clipPath")
var svgAttributes = words("id viewBox width height xmlns version preserveAspectRatio x y x1 x2 y1 y2 cx cy r rx ry fx fy points d transform " +
	"fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin stroke-miterlimit stroke-dasharray stroke-dashoffset opacity " +
	"gradientUnits gradientTransform spreadMethod offset stop-color stop-opacity clip-path clip-rule clipPathUnits")
var localPaint = regexp.MustCompile(`(?i)^url\(#[a-z0-9_.:-]+\)$`)
var safeValue = regexp.MustCompile(`^[a-zA-Z0-9#.,%()+\- \t\r\n]*$`)

func words(list string) map[string]bool {
	out := map[string]bool{}
	for _, key := range strings.Fields(list) {
		out[key] = true
	}
	return out
}

// Icons may be embedded as images or opened directly. Only
// static SVG drawing elements and local paint references are accepted.
func safeSVG(raw []byte) bool {
	const ns = "http://www.w3.org/2000/svg"
	dec := xml.NewDecoder(bytes.NewReader(raw))
	depth, roots := 0, 0
	for {
		before := dec.InputOffset()
		token, err := dec.Token()
		if err == io.EOF {
			return depth == 0 && roots == 1
		}
		if err != nil {
			return false
		}
		switch node := token.(type) {
		case xml.StartElement:
			if node.Name.Space != "" && node.Name.Space != ns || !svgElements[node.Name.Local] || depth >= 64 {
				return false
			}
			if depth == 0 {
				if roots != 0 || node.Name.Local != "svg" || int64(bytes.Index(raw, []byte("<svg"))) != before {
					return false
				}
				roots++
			}
			depth++
			for _, attr := range node.Attr {
				name, v := attr.Name.Local, strings.TrimSpace(attr.Value)
				if attr.Name.Space == "" && name == "role" && depth == 1 && v == "img" {
					continue
				}
				if attr.Name.Space != "" || !svgAttributes[name] {
					return false
				}
				if name == "xmlns" {
					if v != ns {
						return false
					}
				} else if strings.Contains(strings.ToLower(v), "url") {
					if (name != "fill" && name != "stroke" && name != "clip-path") || !localPaint.MatchString(v) {
						return false
					}
				} else if !safeValue.MatchString(v) {
					return false
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(node)) != "" {
				return false
			}
		case xml.Directive:
			return false
		case xml.ProcInst:
			if node.Target != "xml" || roots != 0 {
				return false
			}
		}
	}
}
