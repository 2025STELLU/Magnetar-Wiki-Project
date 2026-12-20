package rendercache

import (
	"strconv"

	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
)

// ViewerDependent is implemented by callbacks that can tell, after a render,
// whether anything they answered depended on who is reading (an off-site
// include checked against the reader's roles, or a page variable such as
// whether the reader voted, substituted into an included page).
type ViewerDependent interface {
	ViewerDependent() bool
}

// check is one in-process callback answer a cached render relied on. A hit
// asks the same question again and only counts if the answer is unchanged.
type check struct {
	kind  checkKind
	arg   string
	flag  bool
	want  string
	wantB bool
	expr  renderer.ExpressionResult
}

type checkKind uint8

const (
	checkI18n checkKind = iota
	checkHasBody
	checkInline
	checkNormalize
	checkInjected
	checkExpr
)

func replay(cb renderer.Callbacks, checks []check) bool {
	for _, c := range checks {
		switch c.kind {
		case checkI18n:
			got, err := cb.GetI18nMessage(c.arg)
			if err != nil || got != c.want {
				return false
			}
		case checkHasBody:
			got, err := cb.ModuleHasBody(c.arg)
			if err != nil || got != c.wantB {
				return false
			}
		case checkInline:
			got, err := cb.ModuleIsInline(c.arg)
			if err != nil || got != c.wantB {
				return false
			}
		case checkNormalize:
			got, err := cb.NormalizePageName(c.arg)
			if err != nil || got != c.want {
				return false
			}
		case checkInjected:
			got, err := cb.GetHTMLInjectedCode(c.arg)
			if err != nil || got != c.want {
				return false
			}
		case checkExpr:
			got, err := cb.EvaluateExpression(c.arg)
			if err != nil || got != c.expr {
				return false
			}
		}
	}
	return true
}

// recorder passes every callback through and notes what the result depended
// on: in-process answers become checks, a module or a reader-specific answer
// taints the render so it is never stored.
type recorder struct {
	inner   renderer.Callbacks
	checks  []check
	tainted bool
	// users is set when the render drew a user, whose look also depends on
	// the clock (a sanction running out), so the entry lives shorter.
	users bool

	// slot names the placeholders this render puts where modules go.
	slot    string
	modules []moduleCall
}

// moduleCall is a module the cached markup leaves a placeholder for. Modules
// can turn on the reader, the clock or the request, so each view renders them
// afresh into the cached page around them.
type moduleCall struct {
	token  string
	name   string
	params map[string]string
	body   string
}

var _ renderer.Callbacks = (*recorder)(nil)

func (r *recorder) note(c check) {
	// Pages repeat the same i18n ids and module names many times over; one
	// check per question is enough.
	for _, have := range r.checks {
		if have.kind == c.kind && have.arg == c.arg {
			return
		}
	}
	r.checks = append(r.checks, c)
}

func (r *recorder) ModuleHasBody(name string) (bool, error) {
	v, err := r.inner.ModuleHasBody(name)
	if err == nil {
		r.note(check{kind: checkHasBody, arg: name, wantB: v})
	}
	return v, err
}

func (r *recorder) ModuleIsInline(name string) (bool, error) {
	v, err := r.inner.ModuleIsInline(name)
	if err == nil {
		r.note(check{kind: checkInline, arg: name, wantB: v})
	}
	return v, err
}

func (r *recorder) RenderModule(name string, params map[string]string, body string) (string, error) {
	if r.slot == "" {
		r.tainted = true
		return r.inner.RenderModule(name, params, body)
	}
	token := r.slot + strconv.Itoa(len(r.modules)) + "z"
	copied := make(map[string]string, len(params))
	for k, v := range params {
		copied[k] = v
	}
	r.modules = append(r.modules, moduleCall{token: token, name: name, params: copied, body: body})
	return token, nil
}

func (r *recorder) RenderUser(user string, avatar bool) (string, error) {
	r.users = true
	return r.inner.RenderUser(user, avatar)
}

func (r *recorder) GetI18nMessage(id string) (string, error) {
	v, err := r.inner.GetI18nMessage(id)
	if err == nil {
		r.note(check{kind: checkI18n, arg: id, want: v})
	}
	return v, err
}

func (r *recorder) GetHTMLInjectedCode(id string) (string, error) {
	v, err := r.inner.GetHTMLInjectedCode(id)
	if err == nil {
		r.note(check{kind: checkInjected, arg: id, want: v})
	}
	return v, err
}

func (r *recorder) GetPageInfo(refs []string) ([]renderer.PartialPageInfo, error) {
	return r.inner.GetPageInfo(refs)
}

func (r *recorder) EvaluateExpression(expr string) (renderer.ExpressionResult, error) {
	v, err := r.inner.EvaluateExpression(expr)
	if err == nil {
		r.note(check{kind: checkExpr, arg: expr, expr: v})
	}
	return v, err
}

func (r *recorder) NormalizePageName(fullName string) (string, error) {
	v, err := r.inner.NormalizePageName(fullName)
	if err == nil {
		r.note(check{kind: checkNormalize, arg: fullName, want: v})
	}
	return v, err
}

func (r *recorder) IncludePages(refs []renderer.IncludeRef) ([]renderer.FetchedPage, error) {
	return r.inner.IncludePages(refs)
}

func (r *recorder) NoSuchInclude(fullName string) (string, error) {
	return r.inner.NoSuchInclude(fullName)
}

func (r *recorder) NextIncludeLevel() (bool, error) {
	return r.inner.NextIncludeLevel()
}

// finish settles taint once the render is over.
func (r *recorder) finish() {
	if vd, ok := r.inner.(ViewerDependent); ok && vd.ViewerDependent() {
		r.tainted = true
	}
}
