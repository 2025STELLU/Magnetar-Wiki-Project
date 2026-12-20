package mail

import (
	"html"
	"regexp"
	"strings"
)

// The site's messages are written as plain text with a light markdown touch:
// blank lines between paragraphs, **bold**, a link alone on its line, and a
// verification code in bold on a line of its own. htmlBody turns that into a
// simple branded card; the plain text goes along as the fallback part.

// Labels are the two fixed strings of the HTML card. The server sets them from
// its locale at start-up; the defaults are for tools and tests.
var Labels = struct{ OpenLink, Footer string }{
	OpenLink: "Open link",
	Footer:   "This message was sent automatically. Please do not reply.",
}

var (
	boldRun  = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	urlRun   = regexp.MustCompile(`https?://[^\s<>"']+`)
	codeLine = regexp.MustCompile(`^\*\*([A-Za-z0-9-]{4,12})\*\*$`)
	lineURL  = regexp.MustCompile(`^https?://\S+$`)
)

// plainText drops the bold markers so the text part reads cleanly.
func plainText(body string) string {
	return boldRun.ReplaceAllString(body, "$1")
}

func inline(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range urlRun.FindAllStringIndex(s, -1) {
		b.WriteString(bold(html.EscapeString(s[last:m[0]])))
		u := html.EscapeString(s[m[0]:m[1]])
		b.WriteString(`<a href="` + u + `" style="color:#5b6cf0;text-decoration:underline;word-break:break-all">` + u + `</a>`)
		last = m[1]
	}
	b.WriteString(bold(html.EscapeString(s[last:])))
	return b.String()
}

func bold(escaped string) string {
	return boldRun.ReplaceAllString(escaped, `<strong style="color:#111827">$1</strong>`)
}

func htmlBody(brand, subject, body string) string {
	body = strings.TrimSpace(body)
	var paras strings.Builder
	button := false
	for _, block := range strings.Split(body, "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		if m := codeLine.FindStringSubmatch(block); m != nil {
			paras.WriteString(`<p style="margin:8px 0 20px"><span style="display:inline-block;padding:14px 22px;border-radius:12px;background:#eef0ff;color:#2b2f77;font:700 30px/1 'SFMono-Regular',Menlo,Consolas,monospace;letter-spacing:8px">` +
				html.EscapeString(m[1]) + `</span></p>`)
			continue
		}
		if lineURL.MatchString(block) && !button {
			button = true
			u := html.EscapeString(block)
			paras.WriteString(`<p style="margin:8px 0 6px"><a href="` + u + `" style="display:inline-block;padding:12px 26px;border-radius:10px;background:#5b6cf0;color:#ffffff;font-weight:600;text-decoration:none">` + html.EscapeString(Labels.OpenLink) + `</a></p>` +
				`<p style="margin:0 0 20px;font-size:12px;line-height:1.6;color:#6b7280;word-break:break-all">` + inline(block) + `</p>`)
			continue
		}
		lines := strings.Split(block, "\n")
		for i := range lines {
			lines[i] = inline(lines[i])
		}
		paras.WriteString(`<p style="margin:0 0 16px">` + strings.Join(lines, "<br>") + `</p>`)
	}
	b := html.EscapeString(brand)
	return `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(subject) + `</title></head>` +
		`<body style="margin:0;padding:0;background:#f3f4f8">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f3f4f8"><tr><td align="center" style="padding:32px 12px">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;border-radius:16px;overflow:hidden;background:#ffffff;box-shadow:0 6px 24px rgba(17,24,39,.08)">` +
		`<tr><td style="padding:22px 32px;background:#14163a;background-image:linear-gradient(120deg,#14163a,#2a2f7a);color:#ffffff;font:700 20px/1.2 -apple-system,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;letter-spacing:.5px">` + b + `</td></tr>` +
		`<tr><td style="padding:30px 32px 14px;color:#374151;font:15px/1.75 -apple-system,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif">` +
		`<h1 style="margin:0 0 18px;font-size:19px;line-height:1.4;color:#111827">` + html.EscapeString(subject) + `</h1>` + paras.String() + `</td></tr>` +
		`<tr><td style="padding:16px 32px 24px;border-top:1px solid #eef0f4;color:#9ca3af;font:12px/1.6 -apple-system,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif">` + b + ` · ` + html.EscapeString(Labels.Footer) + `</td></tr>` +
		`</table></td></tr></table></body></html>`
}
