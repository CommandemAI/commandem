package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/share"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// cmdShare is the thin verb: gather or write through the stores, with the
// format, stripping and validation in internal/share.
func cmdShare(cmd *cobra.Command, args []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 1
	}
	if len(args) == 0 {
		return fail("share needs an action: export or import")
	}
	switch args[0] {
	case "export":
		return shareExport(cmd, args[1:])
	case "import":
		return shareImport(cmd, args[1:])
	}
	return fail("unknown share action %q (export, import)", args[0])
}

func shareFormat(cmd *cobra.Command, file string) (agentdef.Format, error) {
	if name, _ := cmd.Flags().GetString("encoding"); name != "" {
		switch f := agentdef.Format(strings.ToLower(name)); f {
		case agentdef.FormatTOML, agentdef.FormatYAML, agentdef.FormatJSON:
			return f, nil
		}
		return "", fmt.Errorf("unknown --encoding %q (toml, yaml, json)", name)
	}
	if file == "" || file == "-" {
		return agentdef.FormatTOML, nil
	}
	f, err := agentdef.DetectFormat(file)
	if err != nil {
		return "", fmt.Errorf("%v; name the file .toml, .yaml, .yml or .json, or pass --encoding", err)
	}
	return f, nil
}

func shareKinds(cmd *cobra.Command) (map[string]bool, bool, error) {
	raw, _ := cmd.Flags().GetString("kind")
	if strings.TrimSpace(raw) == "" {
		return map[string]bool{share.KindTemplate: true, share.KindLoadout: true}, false, nil
	}
	out := map[string]bool{}
	for _, k := range strings.Split(raw, ",") {
		switch k = strings.TrimSpace(strings.ToLower(k)); k {
		case "templates", "template":
			out[share.KindTemplate] = true
		case "definitions", "definition", "profiles", "profile":
			out[share.KindDefinition] = true
		case "loadouts", "loadout":
			out[share.KindLoadout] = true
		default:
			return nil, false, fmt.Errorf("unknown --kind %q (templates, definitions, loadouts)", k)
		}
	}
	return out, true, nil
}

type shareStripped struct {
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Changes []string `json:"changes"`
}

func shareExport(cmd *cobra.Command, names []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 1
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	out, _ := cmd.Flags().GetString("out")
	if out == "" {
		return fail("share export needs --out FILE (or - for stdout)")
	}
	if out == "-" && jsonOut {
		return fail("--json and --out - would both use stdout; write to a file")
	}
	format, err := shareFormat(cmd, out)
	if err != nil {
		return fail("%v", err)
	}
	kinds, explicit, err := shareKinds(cmd)
	if err != nil {
		return fail("%v", err)
	}
	inPattern, _ := cmd.Flags().GetString("in")
	if inPattern != "" && !explicit {
		kinds[share.KindDefinition] = true
	}
	if kinds[share.KindDefinition] && inPattern == "" {
		return fail("exporting definitions needs --in PROJECT (the project whose .commandem/agents to read)")
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = false
	}
	pick := func(name string, extra ...string) bool {
		if len(names) == 0 {
			return true
		}
		for _, n := range append([]string{name}, extra...) {
			if _, ok := want[n]; ok {
				want[n] = true
				return true
			}
		}
		return false
	}

	file := share.NewFile(resolveVersion(), time.Now())
	var report []shareStripped
	var refusals []string
	add := func(kind, name string, body string, stripped []string, it share.Item) {
		if hits := share.SecretHits(body); len(hits) > 0 {
			refusals = append(refusals, fmt.Sprintf("%s %q: %s", kind, name, strings.Join(hits, "; ")))
			return
		}
		it.Name, it.Body, it.SHA256 = name, body, share.Sum(body)
		switch kind {
		case share.KindTemplate:
			file.Templates = append(file.Templates, it)
		case share.KindDefinition:
			file.Definitions = append(file.Definitions, it)
		default:
			file.Loadouts = append(file.Loadouts, it)
		}
		if len(stripped) > 0 {
			report = append(report, shareStripped{Kind: kind, Name: name, Changes: stripped})
		}
	}

	if kinds[share.KindTemplate] {
		st := swarmtemplate.Open()
		list, err := st.ListReadOnly()
		if err != nil {
			return fail("%v", err)
		}
		for _, s := range list {
			if !pick(s.Name) {
				continue
			}
			_, v, raw, err := st.LoadReadOnly(s.Name, 0)
			if err != nil {
				return fail("template %q: %v", s.Name, err)
			}
			body, stripped, err := share.SanitizeTemplate(raw)
			if err != nil {
				return fail("template %q: %v", s.Name, err)
			}
			add(share.KindTemplate, s.Name, body, stripped, share.Item{Version: v.Version, Revision: v.Revision})
		}
	}
	if kinds[share.KindDefinition] {
		p, code := resolveProject(inPattern)
		if p == nil {
			return code
		}
		ps := agentdef.OpenProject(p.WorkingDir)
		entries, err := os.ReadDir(ps.Dir())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail("read %s: %v", ps.Dir(), err)
		}
		var slugs []string
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			slug := strings.TrimSuffix(e.Name(), ext)
			if _, derr := agentdef.DetectFormat(e.Name()); derr == nil && agentdef.IsSlug(slug) {
				slugs = append(slugs, slug)
			}
		}
		for _, slug := range slugs {
			if !pick(slug) {
				continue
			}
			doc, err := ps.LoadProject(slug)
			if err != nil {
				return fail("definition %q: %v", slug, err)
			}
			f, _ := agentdef.DetectFormat(doc.Path)
			body, stripped, err := share.SanitizeDefinition(doc.Data, f)
			if err != nil {
				return fail("definition %q: %v", slug, err)
			}
			add(share.KindDefinition, slug, body, stripped, share.Item{})
		}
	}
	if kinds[share.KindLoadout] {
		lf, err := loadout.Load()
		if err != nil {
			return fail("%v", err)
		}
		for _, l := range lf.Loadouts {
			if l.BuiltIn && len(names) == 0 {
				continue
			}
			if !pick(l.Name, l.ID) {
				continue
			}
			body, stripped, err := share.SanitizeLoadout(l)
			if err != nil {
				return fail("Loadout %q: %v", l.Name, err)
			}
			add(share.KindLoadout, l.Name, body, stripped, share.Item{})
		}
	}
	var missing []string
	for n, found := range want {
		if !found {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fail("nothing to export named %s (looked in: %s)", strings.Join(missing, ", "), kindList(kinds))
	}
	if len(refusals) > 0 {
		return fail("refusing to export; the secret scan flagged:\n  %s\nremove the credential from the item and retry (nothing was written)", strings.Join(refusals, "\n  "))
	}
	total := len(file.Templates) + len(file.Definitions) + len(file.Loadouts)
	if total == 0 {
		return fail("nothing to export (looked in: %s)", kindList(kinds))
	}
	raw, err := share.Encode(file, format)
	if err != nil {
		return fail("%v", err)
	}
	if out == "-" {
		_, _ = os.Stdout.Write(raw)
	} else {
		if _, err := os.Lstat(out); err == nil {
			if force, _ := cmd.Flags().GetBool("force"); !force {
				return fail("%s already exists; pass --force to replace it", out)
			}
		}
		if err := store.WriteAtomic(out, raw, 0o644); err != nil {
			return fail("%v", err)
		}
	}
	counts := map[string]int{"templates": len(file.Templates), "definitions": len(file.Definitions), "loadouts": len(file.Loadouts)}
	if jsonOut {
		if report == nil {
			report = []shareStripped{}
		}
		return emitJSON(map[string]any{"share_export": map[string]any{"out": out, "encoding": string(format), "counts": counts, "stripped": report}})
	}
	dest := os.Stdout
	if out == "-" {
		dest = os.Stderr
	}
	fmt.Fprintf(dest, "exported %d template(s), %d definition(s), %d Loadout(s) to %s (%s)\n", counts["templates"], counts["definitions"], counts["loadouts"], out, format)
	for _, r := range report {
		fmt.Fprintf(dest, "  stripped from %s %q: %s\n", r.Kind, r.Name, strings.Join(r.Changes, "; "))
	}
	return 0
}

func kindList(k map[string]bool) string {
	var out []string
	for name := range k {
		out = append(out, name)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

type shareImportRow struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Action   string   `json:"action"`
	Target   string   `json:"target,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func shareImport(cmd *cobra.Command, args []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 1
	}
	if len(args) != 1 {
		return fail("share import takes one FILE")
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	replace, _ := cmd.Flags().GetBool("replace")
	into, _ := cmd.Flags().GetString("into")
	if apply && ownerStepsUnattended() {
		return fail("share import --apply is refused inside an unattended agent run or a plugin; it changes routing and dispatch and is the owner's call")
	}
	renames := map[string]string{}
	rn, _ := cmd.Flags().GetStringArray("rename")
	for _, r := range rn {
		old, nw, ok := strings.Cut(r, "=")
		if !ok || strings.TrimSpace(old) == "" || strings.TrimSpace(nw) == "" {
			return fail("--rename takes OLD=NEW, got %q", r)
		}
		renames[strings.TrimSpace(old)] = strings.TrimSpace(nw)
	}
	format, err := shareFormat(cmd, args[0])
	if err != nil {
		return fail("%v", err)
	}
	fi, err := os.Stat(args[0])
	if err != nil {
		return fail("%v", err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > share.MaxFileBytes {
		return fail("%s must be a regular file of at most %d bytes", args[0], share.MaxFileBytes)
	}
	raw, err := readLimited(args[0])
	if err != nil {
		return fail("%v", err)
	}
	f, err := share.Decode(raw, format)
	if err != nil {
		return fail("%v", err)
	}
	checked, problems := share.Validate(f)
	if len(problems) > 0 {
		var lines []string
		for _, p := range problems {
			lines = append(lines, p.String())
		}
		return fail("refusing to import %s; %d item(s) failed:\n  %s\nnothing was written", args[0], len(problems), strings.Join(lines, "\n  "))
	}

	hasDef := false
	for _, c := range checked {
		hasDef = hasDef || c.Kind == share.KindDefinition
	}
	var defStore *agentdef.ProjectStore
	if hasDef {
		if into == "" {
			return fail("the file holds definitions; pass --into PROJECT to say where they go")
		}
		p, code := resolveProject(into)
		if p == nil {
			return code
		}
		defStore = agentdef.OpenProject(p.WorkingDir)
	}
	lf, err := loadout.Load()
	if err != nil {
		return fail("%v", err)
	}
	inbox, err := share.ReadInbox(share.InboxPath())
	if err != nil {
		return fail("%v", err)
	}
	have := map[string]bool{}
	for _, l := range lf.Loadouts {
		have[strings.ToLower(l.Name)] = true
	}

	type write func() error
	var rows []shareImportRow
	var writes []write
	var collisions []string
	for _, c := range checked {
		row := shareImportRow{Kind: c.Kind, Name: c.Name, Warnings: c.Warnings}
		target := c.Name
		if nw, ok := renames[c.Name]; ok && c.Kind != share.KindTemplate {
			target = nw
		}
		switch c.Kind {
		case share.KindTemplate:
			st := swarmtemplate.Open()
			body := c.Item.Body
			row.Action = "save as a new version"
			if swarmtemplate.IsBuiltin(c.Name) && !replace {
				collisions = append(collisions, fmt.Sprintf("template %q would shadow a built-in template; pass --replace to allow it", c.Name))
				continue
			}
			name := c.Name
			writes = append(writes, func() error { _, err := st.Save(name, []byte(body)); return err })
		case share.KindDefinition:
			body := c.Item.Body
			if target != c.Name {
				nb, err := renameDefinition(body, target)
				if err != nil {
					return fail("definition %q: %v", c.Name, err)
				}
				body = nb
				row.Target = target
			}
			_, lerr := defStore.LoadProject(target)
			exists := lerr == nil || !errors.Is(lerr, agentdef.ErrNotFound)
			if exists && !replace {
				collisions = append(collisions, fmt.Sprintf("definition %q already exists in %s; pass --rename %s=NEW or --replace", target, into, c.Name))
				continue
			}
			row.Action = "create"
			if exists {
				row.Action = "replace"
			}
			slug := target
			writes = append(writes, func() error { return defStore.SaveProject(slug, []byte(body)) })
		case share.KindLoadout:
			l := *c.Loadout
			if target != c.Name {
				l.Name = target
				row.Target = target
			}
			exists := have[strings.ToLower(target)] || inbox.Waiting(target)
			if exists && !replace {
				collisions = append(collisions, fmt.Sprintf("Loadout %q already exists or is waiting; pass --rename %s=NEW or --replace", target, c.Name))
				continue
			}
			row.Action = "queue in the app inbox"
			entry := share.InboxEntry{Loadout: l, SourceSHA256: c.Item.SHA256, Replace: exists}
			writes = append(writes, func() error {
				inbox.Add(entry)
				return nil
			})
		}
		rows = append(rows, row)
	}
	if len(collisions) > 0 {
		return fail("refusing to import %s:\n  %s\nnothing was written", args[0], strings.Join(collisions, "\n  "))
	}
	nLoadouts := 0
	for _, r := range rows {
		if r.Kind == share.KindLoadout {
			nLoadouts++
		}
	}
	if apply {
		for i, w := range writes {
			if err := w(); err != nil {
				return fail("write failed at item %d of %d (%v); items before it were written, the rest were not", i+1, len(writes), err)
			}
		}
		if nLoadouts > 0 {
			if err := share.WriteInbox(share.InboxPath(), inbox); err != nil {
				return fail("write Loadout inbox: %v", err)
			}
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"share_import": map[string]any{"applied": apply, "items": rows}})
	}
	verb := "would import"
	if apply {
		verb = "imported"
	}
	for _, r := range rows {
		t := r.Name
		if r.Target != "" {
			t = r.Name + " as " + r.Target
		}
		fmt.Printf("%s %s %q: %s\n", verb, r.Kind, t, r.Action)
		for _, w := range r.Warnings {
			fmt.Printf("  warning: %s\n", w)
		}
	}
	if nLoadouts > 0 && apply {
		fmt.Printf("%d Loadout(s) wait in %s for the app to add on your confirmation\n", nLoadouts, share.InboxPath())
	}
	if !apply {
		fmt.Println("dry run: nothing was written. Pass --apply to write.")
	}
	return 0
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, share.MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > share.MaxFileBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, share.MaxFileBytes)
	}
	return b, nil
}

// renameDefinition gives an imported definition a new slug (and keeps it valid).
func renameDefinition(body, slug string) (string, error) {
	if !agentdef.IsSlug(slug) {
		return "", fmt.Errorf("--rename target %q is not a valid slug", slug)
	}
	obj, err := agentdef.DecodeObject([]byte(body), agentdef.FormatTOML)
	if err != nil {
		return "", err
	}
	obj["slug"] = slug
	out, err := agentdef.EncodeObject(obj, agentdef.FormatTOML)
	if err != nil {
		return "", err
	}
	if _, err := agentdef.Decode(out, agentdef.FormatTOML); err != nil {
		return "", err
	}
	return string(out), nil
}
