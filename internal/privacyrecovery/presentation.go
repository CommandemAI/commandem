package privacyrecovery

import (
	"net/url"
	"time"
)

// Item is the Go-owned presentation shared by the final event and Inbox.
// No prompt, path, account, model, policy text or raw error is copied here.
type Item struct {
	Kind            string    `json:"kind"`
	Urgency         int       `json:"urgency"`
	Project         string    `json:"project"`
	Title           string    `json:"title"`
	Detail          string    `json:"detail"`
	Ref             string    `json:"ref"`
	Action          string    `json:"action"`
	URL             string    `json:"url"`
	Created         time.Time `json:"created"`
	Notify          bool      `json:"notify"`
	Episode         string    `json:"episode"`
	PrivacyRecovery *Episode  `json:"privacy_recovery,omitempty"`
}

func ProjectItem(e Episode) (Item, error) {
	if e.Validate() != nil {
		return Item{}, ErrDescriptor
	}
	title := "A chat input was not sent"
	detail := "Privacy prevented this input from being sent."
	switch e.Descriptor.Scope {
	case Startup:
		title = "A chat request was not sent"
	case Steer:
		title = "A correction was not sent"
	case Mixed:
		title = "A combined input was not sent"
	case Continuation:
		title = "An automatic continuation was not sent"
		detail = "The original request was already accepted. Privacy prevented its automatic continuation."
	}
	switch e.Descriptor.Kind {
	case ReviewRequired:
		detail += " Review the project's Privacy settings before choosing how to continue."
	case CheckFailed:
		detail += " The privacy check could not be completed."
	case Blocked:
		detail += " The privacy policy blocked this request."
	}
	if e.Descriptor.AuditFailed {
		detail += " Privacy auditing could not be completed."
	}
	if e.Publication == Unavailable {
		detail += " This notice could not be saved."
	}
	if e.Publication == PersistenceUnknown {
		detail += " Whether this notice was saved is unknown."
	}
	if e.Descriptor.Retention == Ephemeral {
		detail += " This notice lasts only for this private chat."
	}
	detail += " The exact chat is unavailable here; Open project to continue. Reviewed only dismisses this notice and grants no permission."
	// Action is a structural native "open " prefix; the rest is one project
	// argument, never shell source. Quoting here would change the project name.
	return Item{Kind: "blocked", Urgency: 68, Project: e.Descriptor.Project, Title: title, Detail: detail,
		Ref: e.Descriptor.ID, Episode: e.Descriptor.ID, Action: "open " + e.Descriptor.Project,
		URL: "commandem://open/" + url.PathEscape(e.Descriptor.Project), Created: e.Descriptor.CreatedAt,
		Notify: false, PrivacyRecovery: &e}, nil
}
