package contract

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// This file is the C# backend of the contract generator: a second,
// Go-only emitter alongside GenerateSchema (schema.go), reflecting the
// SAME internal/contract (and, via embedding, internal/project) Go type
// graph directly into idiomatic C# `record` types for the WinUI 3 client
// (Mission m-eced4d8a). It is the Go-emitter option docs/design-api-
// contract.md section 5's C# table row recorded as "two live options
// rather than decided now" (NJsonSchema/NSwag over the JSON Schema files,
// or a Go emitter over the type graph, "given the Swift precedent
// generalizes cheaply"). That decision was deferred because Windows was
// the lowest-priority, furthest-out client with no real C# code to
// validate against yet; Mission m-eced4d8a starting (the owner's Windows
// 11 ARM VM made agent-buildable, 2026-10-15) is the trigger that resolves
// it. The Go-emitter path is chosen here, matching the Swift plan rather
// than NSwag, so client codegen for the two Go-only outputs (Swift,
// C#) stays architecturally consistent, and because reusing this
// package's own reflection walker (already proven by GenerateSchema)
// costs little next to standing up a second dotnet-tool dependency this
// unit's generator has no other use for.
//
// Output lands under windows/Commandem.Contract/Generated/, COMMITTED
// (unlike contract/gen/'s gitignored npx output for TypeScript/Kotlin):
// this emitter has no external toolchain step to repeat, so there is
// nothing dev-time-only about it -- the same reasoning that keeps
// contract/schema/*.v1.json checked in. csharp_test.go's
// TestContractCSharpInSync is the drift gate, mirroring
// TestContractSchemasInSync's byte-for-byte discipline.

// CSharpNamespace is the namespace (and RootNamespace in
// windows/Commandem.Contract/Commandem.Contract.csproj) every generated
// C# contract type lives in.
const CSharpNamespace = "Commandem.Contract"

// csharpSharedFile is the filename holding every named type referenced by
// two or more payloads (e.g. SuggestionAction and FleetAttentionItem, both
// reachable from `status` and `stream_snapshot`) -- declaring a shared type
// once avoids a duplicate-record compile error across generated files
// that all share one namespace/assembly.
const csharpSharedFile = "Shared.g.cs"

// csharpProperty is one flattened field destined to become a C# property:
// its wire (json) name, Go type, and whether schema.go's requiredness rule
// (no `omitempty` tag) applies. See fieldType's doc comment for the exact
// nullability rule, which mirrors schema.go's makeNullable/addStructFields
// precisely so the JSON Schema and the C# records never silently diverge
// in what they consider optional.
type csharpProperty struct {
	jsonName string
	goType   reflect.Type
	required bool
}

// flattenCSharpFields walks t's fields into an ordered, deduplicated
// property list, honoring the SAME anonymous-embedding promotion rule as
// schema.go's addStructFields (an embedded field with no JSON name --
// project.Project inside StreamProject is the real case -- promotes its
// OWN fields to the parent instead of nesting under a key). A later
// same-named field overwrites an earlier promoted one, matching
// encoding/json's shallower-wins precedence and schema.go's existing
// comment on the same rule.
func flattenCSharpFields(t reflect.Type) []csharpProperty {
	var props []csharpProperty
	index := map[string]int{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue // unexported
			}
			tag := f.Tag.Get("json")
			parts := strings.Split(tag, ",")
			name := parts[0]
			if name == "-" {
				continue
			}
			if name == "" && f.Anonymous {
				embedded := f.Type
				for embedded.Kind() == reflect.Pointer {
					embedded = embedded.Elem()
				}
				if embedded.Kind() == reflect.Struct {
					walk(embedded)
				}
				continue
			}
			if name == "" {
				continue
			}
			omitempty := false
			for _, opt := range parts[1:] {
				if opt == "omitempty" {
					omitempty = true
				}
			}
			prop := csharpProperty{jsonName: name, goType: f.Type, required: !omitempty}
			if idx, ok := index[name]; ok {
				props[idx] = prop
			} else {
				index[name] = len(props)
				props = append(props, prop)
			}
		}
	}
	walk(t)
	return props
}

// elemType derefs a pointer and unwraps a slice/array/map to its leaf
// element type, repeatedly -- used only to find the next STRUCT type to
// recurse into while discovering the type graph, never to decide
// nullability (fieldType below handles that from the original,
// un-dereferenced type).
func elemType(t reflect.Type) reflect.Type {
	for {
		switch t.Kind() {
		case reflect.Pointer:
			t = t.Elem()
		case reflect.Slice, reflect.Array:
			t = t.Elem()
		case reflect.Map:
			t = t.Elem()
		default:
			return t
		}
	}
}

// discoverCSharpTypes returns root, plus every distinct named struct type
// (excluding time.Time) reachable from root's flattened fields, in
// first-discovery (depth-first, field-declaration) order -- deterministic
// because reflect.Type.Field order is fixed by the Go source. Used both to
// decide which payload file a type belongs in and, for the root type
// itself, to know what to render into that payload's own file.
func discoverCSharpTypes(root reflect.Type) []reflect.Type {
	visited := map[reflect.Type]bool{}
	var order []reflect.Type
	var visit func(reflect.Type)
	visit = func(t reflect.Type) {
		if visited[t] {
			return
		}
		visited[t] = true
		order = append(order, t)
		for _, p := range flattenCSharpFields(t) {
			et := elemType(p.goType)
			if et.Kind() == reflect.Struct && et != timeType {
				visit(et)
			}
		}
	}
	visit(root)
	return order
}

// csharpBaseType returns t's C# type text with NO nullability suffix,
// dereferencing a pointer first (a pointer contributes nullability, which
// fieldType applies at the field call site, not here -- composing a base
// type is otherwise identical whether or not the field itself is a
// pointer). None of today's payloads nest a pointer inside a slice/map
// element, but a pointer element still resolves (rather than erroring) if
// one is ever added, for defense in depth.
func csharpBaseType(t reflect.Type) (string, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string", nil
	case reflect.Bool:
		return "bool", nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32:
		return "int", nil
	case reflect.Int64:
		return "long", nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return "int", nil
	case reflect.Uint64:
		return "long", nil
	case reflect.Float32:
		return "float", nil
	case reflect.Float64:
		return "double", nil
	case reflect.Slice, reflect.Array:
		elem, err := csharpBaseType(t.Elem())
		if err != nil {
			return "", err
		}
		return "List<" + elem + ">", nil
	case reflect.Map:
		key, err := csharpBaseType(t.Key())
		if err != nil {
			return "", err
		}
		val, err := csharpBaseType(t.Elem())
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Dictionary<%s, %s>", key, val), nil
	case reflect.Struct:
		if t == timeType {
			return "DateTimeOffset", nil
		}
		return t.Name(), nil
	case reflect.Interface:
		return "object", nil
	default:
		return "", fmt.Errorf("unsupported kind %s for C# generation", t.Kind())
	}
}

// fieldType resolves one property's full C# type text, including a
// trailing `?` where needed. The nullability rule deliberately mirrors
// schema.go's two rules so the JSON Schema and the C# records can never
// silently disagree on what is optional:
//
//   - A pointer, slice, or map field is nullable REGARDLESS of its
//     `omitempty` tag -- Go's zero value for these kinds (nil) marshals to
//     a literal JSON `null`, proven against real output (see schema.go's
//     makeNullable doc comment); the field is always present on the wire,
//     but its value can be null.
//   - Any `omitempty`-tagged field is nullable because it may be ABSENT
//     from the wire entirely; a nullable C# property models "missing"
//     the same way it models "present but null" (both leave the property
//     at its declared default).
//
// Requiredness is read purely from the `omitempty` tag text, the same
// documented, accepted imprecision schema.go's addStructFields carries
// (e.g. a struct-typed field tagged `omitempty` that Go's own encoding/
// json never actually omits, such as InboxItem.Created before its
// MarshalJSON override): permissive-but-not-wrong, never a decode
// failure, see docs/design-api-contract.md section 6.1.
func fieldType(t reflect.Type, requiredTag bool) (string, error) {
	nullableKind := false
	probe := t
	for probe.Kind() == reflect.Pointer {
		nullableKind = true
		probe = probe.Elem()
	}
	switch probe.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		nullableKind = true
	}
	base, err := csharpBaseType(t)
	if err != nil {
		return "", err
	}
	if nullableKind || !requiredTag {
		return base + "?", nil
	}
	return base, nil
}

// defaultExpr returns the `= ...;` initializer (or "" for a self-
// defaulting value type) that keeps a REQUIRED, non-nullable property
// from tripping nullable-reference-type warnings: an empty string for
// `string`, an empty collection literal for `List<T>`/`Dictionary<K,V>`,
// and a parameterless-constructed instance for a required nested record
// (none exist among today's payloads -- every struct-typed field is
// either a pointer or `omitempty` -- but the fallback stays correct if
// one is ever added, since every generated record has an implicit
// parameterless constructor).
func defaultExpr(base string) string {
	switch {
	case base == "string":
		return ` = "";`
	case strings.HasPrefix(base, "List<"), strings.HasPrefix(base, "Dictionary<"):
		return " = new();"
	case base == "bool", base == "int", base == "long", base == "float", base == "double", base == "DateTimeOffset", base == "object":
		return ""
	default:
		return " = new();"
	}
}

// pascalCase converts a snake_case wire/payload name ("working_dir",
// "stream_attention_enter") to PascalCase ("WorkingDir",
// "StreamAttentionEnter"), used for both C# property names (from a JSON
// tag) and generated filenames (from a payload ID) -- the one naming rule
// this emitter has, deliberately simple (no acronym special-casing) to
// match the mechanical, no-hand-curated-exceptions spirit of the
// TypeScript/Kotlin generators.
func pascalCase(name string) string {
	parts := strings.Split(name, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]))
		if len(p) > 1 {
			b.WriteString(p[1:])
		}
	}
	return b.String()
}

// renderCSharpRecord emits one `public sealed record <Name> { ... }` block
// for t, with a `[JsonPropertyName]` attribute per flattened field. doc is
// an optional one-line `/// <summary>` (empty for a type with no better
// description than its own name).
func renderCSharpRecord(t reflect.Type, doc string) (string, error) {
	var b strings.Builder
	if doc != "" {
		fmt.Fprintf(&b, "/// <summary>\n/// %s\n/// </summary>\n", doc)
	}
	fmt.Fprintf(&b, "public sealed record %s\n{\n", t.Name())
	props := flattenCSharpFields(t)
	for i, p := range props {
		base, err := csharpBaseType(p.goType)
		if err != nil {
			return "", fmt.Errorf("%s.%s: %w", t.Name(), p.jsonName, err)
		}
		typeText, err := fieldType(p.goType, p.required)
		if err != nil {
			return "", fmt.Errorf("%s.%s: %w", t.Name(), p.jsonName, err)
		}
		propName := pascalCase(p.jsonName)
		fmt.Fprintf(&b, "    [JsonPropertyName(%q)]\n", p.jsonName)
		def := ""
		if typeText == base { // not nullable -- required, needs a safe default
			def = defaultExpr(base)
		}
		fmt.Fprintf(&b, "    public %s %s { get; init; }%s\n", typeText, propName, def)
		if i != len(props)-1 {
			b.WriteString("\n")
		}
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// csharpFileHeader is the fixed banner + using block every generated file
// starts with. Fixed regardless of which usings a particular file's types
// actually need (simpler and more robust than computing a minimal set; an
// unused `using` is not a C# compile error).
func csharpFileHeader(sourceNote string) string {
	return fmt.Sprintf(`// <auto-generated>
// Generated by `+"`go run ./internal/contract/gen -lang csharp`"+` (also
// `+"`make generate-contract-cs`"+`).
// Source: %s.
// Do not hand-edit -- internal/contract/csharp_test.go's
// TestContractCSharpInSync fails the build on drift. See
// docs/design-api-contract.md section 5.
// </auto-generated>
#nullable enable

using System;
using System.Collections.Generic;
using System.Text.Json.Serialization;

namespace %s;

`, sourceNote, CSharpNamespace)
}

// GenerateCSharpFiles reflects over every registered payload (Payloads())
// and returns the full set of generated C# files, keyed by filename (e.g.
// "Status.g.cs", "Shared.g.cs"), ready to write under
// windows/Commandem.Contract/Generated/. A type reachable from exactly one
// payload's graph is rendered into that payload's own file (mirroring the
// JSON Schema generator's one-file-per-payload layout); a type reachable
// from two or more payloads (SuggestionAction, FleetAttentionItem -- both
// reachable from `status` and `stream_snapshot`) is rendered once into the
// shared csharpSharedFile instead, since every generated file lives in the
// same namespace/assembly and a duplicate record declaration would not
// compile.
func GenerateCSharpFiles() (map[string][]byte, error) {
	specs := Payloads()

	// Pass 1: discover every payload's full type closure and tally owners.
	owners := map[reflect.Type]map[string]bool{}
	closures := map[string][]reflect.Type{} // payload ID -> discovery-order closure
	for _, spec := range specs {
		t := spec.Type
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		closure := discoverCSharpTypes(t)
		closures[spec.ID] = closure
		for _, ct := range closure {
			if owners[ct] == nil {
				owners[ct] = map[string]bool{}
			}
			owners[ct][spec.ID] = true
		}
	}

	// Pass 2: partition into per-payload files + the shared file.
	files := map[string][]byte{}
	sharedTypes := map[reflect.Type]bool{}
	for t, o := range owners {
		if len(o) > 1 {
			sharedTypes[t] = true
		}
	}

	for _, spec := range specs {
		var b strings.Builder
		t := spec.Type
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		b.WriteString(csharpFileHeader(fmt.Sprintf("internal/contract.%s (payload %q)", t.Name(), spec.ID)))
		first := true
		for _, ct := range closures[spec.ID] {
			if sharedTypes[ct] {
				continue
			}
			doc := ""
			if ct == t {
				doc = spec.Description
			}
			if !first {
				b.WriteString("\n")
			}
			first = false
			record, err := renderCSharpRecord(ct, doc)
			if err != nil {
				return nil, fmt.Errorf("payload %s: %w", spec.ID, err)
			}
			b.WriteString(record)
		}
		files[pascalCase(spec.ID)+".g.cs"] = []byte(b.String())
	}

	if len(sharedTypes) > 0 {
		var shared []reflect.Type
		for t := range sharedTypes {
			shared = append(shared, t)
		}
		sort.Slice(shared, func(i, j int) bool { return shared[i].Name() < shared[j].Name() })
		var b strings.Builder
		b.WriteString(csharpFileHeader("internal/contract types referenced by more than one payload"))
		for i, t := range shared {
			if i != 0 {
				b.WriteString("\n")
			}
			record, err := renderCSharpRecord(t, "")
			if err != nil {
				return nil, fmt.Errorf("shared type %s: %w", t.Name(), err)
			}
			b.WriteString(record)
		}
		files[csharpSharedFile] = []byte(b.String())
	}

	return files, nil
}
