package playstore

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Change is one line of the diff between the checked-in listing and Play.
type Change struct {
	Area    string `json:"area"`   // details | listing | images
	Target  string `json:"target"` // e.g. "en-US/phoneScreenshots"
	Status  string `json:"status"` // unchanged | changed | new
	Summary string `json:"summary"`

	apply func(c *Client, edit string) error
}

// Manual is a listing item the API cannot set; the owner does it in Play Console.
type Manual struct {
	Item string `json:"item"`
	Why  string `json:"why"`
}

// Plan is the diff, and with Execute the record of what was pushed.
type Plan struct {
	Package   string   `json:"package"`
	EditID    string   `json:"edit_id,omitempty"`
	Executed  bool     `json:"executed"`
	Committed bool     `json:"committed"`
	Changes   []Change `json:"changes"`
	Manual    []Manual `json:"manual_checklist"`
}

// Pending counts the changes that would be (or were) pushed.
func (p Plan) Pending() int {
	n := 0
	for _, c := range p.Changes {
		if c.Status != "unchanged" {
			n++
		}
	}
	return n
}

// SyncOptions controls Sync. Without Execute it only reads.
type SyncOptions struct {
	Execute bool
	// Confirm is asked once, with the plan, before anything is written.
	Confirm func(Plan) bool
}

const apiRefs = "https://developers.google.com/android-publisher/api-ref/rest/v3/edits (resources: details, images, listings, ...); " +
	"https://developers.google.com/android-publisher/api-ref/rest/v3/AppImageType (phone, sevenInch, tenInch, tv, wear, icon, featureGraphic, tvBanner)"

// ManualChecklist is what the Publishing API v3 does not expose. Graded:
// read from the API reference pages above on 2026-11-30; absence of a
// resource there is the evidence, so re-check when the API changes.
func ManualChecklist(local Local) []Manual {
	m := []Manual{
		{"Content rating (IARC questionnaire)", "no androidpublisher v3 resource covers it; Play Console > Policy > App content"},
		{"Target audience and content", "no androidpublisher v3 resource covers it; Play Console > Policy > App content"},
		{"Ads declaration", "no androidpublisher v3 resource covers it; Play Console > Policy > App content"},
		{"App access (instructions for reviewers)", "no androidpublisher v3 resource covers it; Play Console > Policy > App content"},
		{"Data safety form", "no androidpublisher v3 resource covers it; Play Console > Policy > App content (draft in android/store/data-safety.md)"},
	}
	why := "AppImageType has no foldable value, so foldable screenshots are added by hand in Play Console > Store presence > Main store listing"
	item := "Foldable screenshots (1:1, 4:3, 10:16)"
	if len(local.NoAPISets) > 0 {
		item += ": captured locally: " + strings.Join(local.NoAPISets, ", ")
	}
	m = append(m, Manual{item, why})
	return m
}

func equalHashes(local []LocalImage, remote []RemoteImage) bool {
	if len(local) != len(remote) {
		return false
	}
	for i := range local {
		if local[i].SHA256 != remote[i].SHA256 {
			return false
		}
	}
	return true
}

// Sync diffs the local listing against Play inside one edit. Dry run reads
// only (an edit is opened to read and always discarded). With Execute, after
// Confirm, it applies just the changed items and commits the edit. Any
// failure discards the edit, so nothing partial is ever published.
func Sync(ctx context.Context, c *Client, src Source, local Local, opts SyncOptions) (plan Plan, err error) {
	plan.Package = c.Package
	plan.Manual = ManualChecklist(local)
	edit, err := c.InsertEdit()
	if err != nil {
		return plan, err
	}
	plan.EditID = edit
	committed := false
	defer func() {
		if !committed {
			_ = c.DeleteEdit(edit)
		}
	}()

	lang := src.DefaultLanguage
	// details
	rd, err := c.GetDetails(edit)
	if err != nil {
		return plan, err
	}
	var dpatch Details
	var dnotes []string
	for _, f := range []struct {
		name       string
		want, have string
		set        func(string)
	}{
		{"default language", src.DefaultLanguage, rd.DefaultLanguage, func(v string) { dpatch.DefaultLanguage = v }},
		{"contact website", src.Contact.Website, rd.ContactWebsite, func(v string) { dpatch.ContactWebsite = v }},
		{"contact email", src.Contact.Email, rd.ContactEmail, func(v string) { dpatch.ContactEmail = v }},
		{"contact phone", src.Contact.Phone, rd.ContactPhone, func(v string) { dpatch.ContactPhone = v }},
	} {
		if f.want != "" && f.want != f.have {
			f.set(f.want)
			dnotes = append(dnotes, f.name)
		}
	}
	if len(dnotes) > 0 {
		p := dpatch
		plan.Changes = append(plan.Changes, Change{Area: "details", Target: "contact", Status: "changed",
			Summary: strings.Join(dnotes, ", "), apply: func(c *Client, e string) error { return c.PatchDetails(e, p) }})
	} else {
		plan.Changes = append(plan.Changes, Change{Area: "details", Target: "contact", Status: "unchanged", Summary: "contact details match"})
	}

	// listings
	langs := make([]string, 0, len(src.Listings))
	for l := range src.Listings {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	for _, l := range langs {
		want := src.Listings[l]
		got, err := c.GetListing(edit, l)
		if err != nil {
			return plan, err
		}
		l, want := l, want
		apply := func(c *Client, e string) error { return c.PutListing(e, l, want) }
		switch {
		case got == nil:
			plan.Changes = append(plan.Changes, Change{Area: "listing", Target: l, Status: "new", Summary: "no listing yet: title, short and full description", apply: apply})
		default:
			var diff []string
			if got.Title != want.Title {
				diff = append(diff, "title")
			}
			if got.ShortDescription != want.ShortDescription {
				diff = append(diff, "short description")
			}
			if got.FullDescription != want.FullDescription {
				diff = append(diff, "full description")
			}
			if want.Video != "" && got.Video != want.Video {
				diff = append(diff, "video")
			}
			if len(diff) == 0 {
				plan.Changes = append(plan.Changes, Change{Area: "listing", Target: l, Status: "unchanged", Summary: "text matches"})
			} else {
				plan.Changes = append(plan.Changes, Change{Area: "listing", Target: l, Status: "changed", Summary: strings.Join(diff, ", "), apply: apply})
			}
		}
	}

	// images, default language only
	types := make([]string, 0, len(local.Images))
	for t := range local.Images {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, typ := range types {
		li := local.Images[typ]
		remote, err := c.ListImages(edit, lang, typ)
		if err != nil {
			return plan, err
		}
		typ := typ
		target := lang + "/" + typ
		apply := func(c *Client, e string) error {
			if err := c.DeleteAllImages(e, lang, typ); err != nil {
				return err
			}
			for _, im := range li {
				if err := c.UploadImage(e, lang, typ, im.Path); err != nil {
					return err
				}
			}
			return nil
		}
		switch {
		case equalHashes(li, remote):
			plan.Changes = append(plan.Changes, Change{Area: "images", Target: target, Status: "unchanged", Summary: fmt.Sprintf("%d image(s), sha256 match", len(li))})
		case len(remote) == 0:
			plan.Changes = append(plan.Changes, Change{Area: "images", Target: target, Status: "new", Summary: fmt.Sprintf("upload %d image(s), none on Play", len(li)), apply: apply})
		default:
			plan.Changes = append(plan.Changes, Change{Area: "images", Target: target, Status: "changed",
				Summary: fmt.Sprintf("replace %d remote with %d local image(s); %d differ by sha256", len(remote), len(li), diffCount(li, remote)), apply: apply})
		}
	}

	if !opts.Execute || plan.Pending() == 0 {
		return plan, nil
	}
	if opts.Confirm == nil || !opts.Confirm(plan) {
		return plan, errors.New("declined: nothing was changed on Play")
	}
	for _, ch := range plan.Changes {
		if ch.apply == nil {
			continue
		}
		if err := ch.apply(c, edit); err != nil {
			return plan, fmt.Errorf("applying %s %s: %w (edit discarded, nothing published)", ch.Area, ch.Target, err)
		}
	}
	plan.Executed = true
	if err := c.Commit(edit); err != nil {
		return plan, fmt.Errorf("commit: %w (edit discarded, nothing published)", err)
	}
	committed, plan.Committed = true, true
	return plan, nil
}

func diffCount(local []LocalImage, remote []RemoteImage) int {
	n := len(local)
	if len(remote) > n {
		n = len(remote)
	}
	d := 0
	for i := 0; i < n; i++ {
		if i >= len(local) || i >= len(remote) || local[i].SHA256 != remote[i].SHA256 {
			d++
		}
	}
	return d
}
