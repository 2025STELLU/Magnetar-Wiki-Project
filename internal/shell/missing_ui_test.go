package shell

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMissingStatusAndPresentation(t *testing.T) {
	r := testRenderer(t)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req := httptest.NewRequest(method, "/-/sealed-fixture", nil)
		w := httptest.NewRecorder()
		r.Missing(w, req, "Fixture < unavailable")
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d; want 404", method, w.Code)
		}
		body := w.Body.String()
		if method == http.MethodHead && body != "" {
			t.Fatal("HEAD response has a body")
		}
		if method == http.MethodGet && (!strings.Contains(body, "mw-missing-code") ||
			!strings.Contains(body, "Fixture &lt; unavailable") || !strings.Contains(body, `href="/search:site"`)) {
			t.Fatal("system fallback should use the article-style panel with plain-text message and search")
		}
	}
}
