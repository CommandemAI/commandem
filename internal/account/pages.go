package account

import (
	"html/template"
	"net/http"
)

// PrivacyNotice is the text shown wherever a person is asked to create an
// account. %s is the privacy contact.
const PrivacyNotice = "A Commandem account is optional. If you create one, we store your account id, the email address your sign-in provider verified, " +
	"the id that provider uses for you, and when you created the account. We do not receive or store your prompts, code, agent output, approvals " +
	"or anything else from your machines. We do not store your name, your password (there is none) or your IP address. " +
	"You can delete your account at any time from this page; deletion is immediate."

// The pages are deliberately plain: the response policy allows no script,
// style or image, so there is nothing on them to attack. The website and
// the apps carry the designed entry points and link here.
var pages = template.Must(template.New("pages").Parse(`
{{define "home"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Commandem account</title></head><body>
<h1>Create your Commandem account</h1>
{{if .Deleted}}<p>Your Commandem account is deleted. Its sign-in links no longer work.</p>{{end}}
<p>Optional. Commandem works without it.</p>
<ul>{{range .Providers}}<li><a href="/auth/login/{{.Name}}">Sign in with {{.Label}}</a></li>{{end}}</ul>
<p>{{.Notice}} Questions: {{.Contact}}.</p>
</body></html>{{end}}
{{define "confirm"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Sign in to Commandem</title></head><body>
<h1>Sign in to the Commandem app?</h1>
<p>You are about to sign in to the Commandem app as {{.Email}}. Continue only if you just chose to sign in from the app on your Mac.</p>
<form method="post" action="/auth/app/confirm"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Continue to the app</button></form>
<p>If you did not start this, close this window. Nothing has been shared with any app.</p>
</body></html>{{end}}
{{define "account"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Your Commandem account</title></head><body>
<h1>Your Commandem account</h1>
<p>Signed in as {{.Account.Email}}.</p>
<h2>What is stored</h2>
<ul><li>Account id: {{.Account.ID}}</li><li>Created: {{.Account.Created}}</li>
{{range .Account.Emails}}<li>Verified email: {{.}}</li>{{end}}
{{range .Linked}}<li>Linked: {{.}}</li>{{end}}</ul>
{{if .Unlinked}}<h2>Add another way to sign in</h2>
{{range .Unlinked}}<form method="post" action="/auth/link/{{.Name}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Link {{.Label}}</button></form>{{end}}{{end}}
<h2>Sign out</h2>
<form method="post" action="/auth/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Sign out</button></form>
<h2>Delete account</h2>
<p>This removes everything listed above, at once. It cannot be undone.</p>
<form method="post" action="/v1/account/delete"><input type="hidden" name="csrf" value="{{.CSRF}}">
<label><input type="checkbox" name="confirm" value="delete" required> Delete my Commandem account</label> <button>Delete account</button></form>
<p>{{.Notice}} Questions: {{.Contact}}.</p>
</body></html>{{end}}
`))

type providerChoice struct{ Name, Label string }

func (s *Server) choices(skip map[string]bool) []providerChoice {
	out := []providerChoice{}
	for _, name := range s.offered() {
		if !skip[name] {
			out = append(out, providerChoice{name, providerLabel[name]})
		}
	}
	return out
}

func (s *Server) page(w http.ResponseWriter, name string, data map[string]any) {
	data["Notice"], data["Contact"] = PrivacyNotice, s.c.Contact
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	pages.ExecuteTemplate(w, name, data)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.authenticate(r); ok && c.cookie {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	s.page(w, "home", map[string]any{"Providers": s.choices(nil), "Deleted": r.URL.Query().Get("deleted") == "1"})
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request) {
	c, ok := s.authenticate(r)
	if !ok || !c.cookie {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	linked, have := []string{}, map[string]bool{}
	for _, i := range c.account.Identities {
		linked, have[i.Provider] = append(linked, providerLabel[i.Provider]), true
	}
	s.page(w, "account", map[string]any{"Account": s.describe(c.account), "Linked": linked,
		"Unlinked": s.choices(have), "CSRF": s.keys.csrfToken(c.session.Hash)})
}
