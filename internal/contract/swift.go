package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// GenerateSwiftFiles emits only the explicitly supported news and agent-catalog slices.
// Every selected reachable type is validated before any output is returned.
// Optionality follows the schema: absence and a present null are distinct.
func GenerateSwiftFiles(ids []string) (map[string][]byte, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("Swift generation requires explicit payload IDs")
	}
	specs := map[string]PayloadSpec{}
	for _, s := range Payloads() {
		specs[s.ID] = s
	}
	seen := map[string]bool{}
	selected := make([]PayloadSpec, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			return nil, fmt.Errorf("duplicate Swift payload %q", id)
		}
		seen[id] = true
		s, ok := specs[id]
		if !ok {
			return nil, fmt.Errorf("unknown Swift payload %q", id)
		}
		if id != "project_news" && id != "project_news_unavailable" && id != "agent_catalog" {
			return nil, fmt.Errorf("unsupported Swift payload %q", id)
		}
		selected = append(selected, s)
	}
	return generateSwiftSpecs(selected)
}

type swiftField struct {
	name, wire, base   string
	optional, nullable bool
	// defaultLiteral is set only for a "wire:\"default\"" field (see visit's
	// tag handling below): the Swift PROPERTY stays non-optional, but the
	// decoder falls back to this literal when the key is absent, instead of
	// throwing. This is the additive/backward-compatible counterpart to a
	// true optional field (which decodes absence as nil): it exists for a
	// field whose Go zero value IS its honest "nothing to report" meaning
	// (a fold count of 0, an empty oldest timestamp), so an OLDER producer
	// that predates the field, or any producer that omits it via its own
	// `omitempty` tag, must decode identically to a producer that sent the
	// zero value explicitly -- never a decode error (CLAUDE.md "Contract
	// resilience": decoders degrade, they don't blank; Mission: m-6719091c).
	defaultLiteral string
}
type swiftStruct struct {
	name   string
	fields []swiftField
}

var swiftKeywords = strings.Fields("associatedtype borrowing break case catch class consuming continue convenience copy default defer deinit do dynamic else enum extension fallthrough false fileprivate final for func get guard if import in indirect infix init inout internal is isolated lazy let macro mutating nil nonisolated nonmutating open operator optional override package postfix precedencegroup prefix private protocol public repeat required rethrows return self Self set some static struct subscript super switch throws throw true try typealias unowned var weak where while willSet didSet any as await async actor sending")

func swiftIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if !(r == '_' || unicode.IsLetter(r) || i > 0 && unicode.IsDigit(r)) || r > 127 {
			return false
		}
	}
	for _, k := range swiftKeywords {
		if s == k {
			return false
		}
	}
	return true
}

// A wire field may be a Swift keyword, such as the catalog's "static".
// Escape its emitted references while retaining the raw name for collision
// checks and leaving type-name validation unchanged.
func swiftFieldIdentifier(s string) (string, bool) {
	if swiftIdentifier(s) {
		return s, true
	}
	for _, keyword := range swiftKeywords {
		if s == keyword {
			return "`" + s + "`", true
		}
	}
	return "", false
}

func swiftProperty(s string) string {
	p := strings.Split(s, "_")
	for i := 1; i < len(p); i++ {
		if p[i] != "" {
			p[i] = strings.ToUpper(p[i][:1]) + p[i][1:]
		}
	}
	return strings.Join(p, "")
}
func swiftFile(id string) string {
	p := strings.Split(id, "_")
	for i := range p {
		if p[i] != "" {
			p[i] = strings.ToUpper(p[i][:1]) + p[i][1:]
		}
	}
	return strings.Join(p, "") + ".g.swift"
}

// swiftDefaultLiteral returns the Swift literal a wire:"default" field falls
// back to when absent -- the type's own zero value, matching Go's own
// json.Unmarshal behavior for a missing field into that Go type. Scoped to
// the scalar kinds a defaulted field can actually need; anything else is
// refused rather than guessing a default that might not be the honest
// "nothing to report" value for that type.
func swiftDefaultLiteral(base string) (string, error) {
	switch base {
	case "Int64":
		return "0", nil
	case "String":
		return "\"\"", nil
	case "Bool":
		return "false", nil
	default:
		return "", fmt.Errorf("wire:\"default\" unsupported for Swift type %s", base)
	}
}

func generateSwiftSpecs(specs []PayloadSpec) (map[string][]byte, error) {
	if len(specs) == 0 {
		return nil, fmt.Errorf("empty Swift graph")
	}
	specs = append([]PayloadSpec(nil), specs...)
	sort.Slice(specs, func(i, j int) bool { return specs[i].ID < specs[j].ID })
	marshal := reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	names := map[string]reflect.Type{}
	owners := map[reflect.Type]string{}
	files := map[string]bool{}
	graphs := map[string][]swiftStruct{}
	for _, spec := range specs {
		filename := swiftFile(spec.ID)
		if spec.ID == "" || files[filename] {
			return nil, fmt.Errorf("ambiguous Swift output %q", filename)
		}
		files[filename] = true
		active := map[reflect.Type]bool{}
		done := map[reflect.Type]bool{}
		var graph []swiftStruct
		var visit func(reflect.Type) error
		var fieldType func(reflect.Type, bool) (string, bool, error)
		fieldType = func(t reflect.Type, optional bool) (string, bool, error) {
			if t == timeType {
				if optional {
					return "", false, fmt.Errorf("optional time unsupported")
				}
				return "String", false, nil
			}
			if t.Implements(marshal) || reflect.PointerTo(t).Implements(marshal) {
				return "", false, fmt.Errorf("custom JSON marshaler %s", t)
			}
			if t.PkgPath() != "" && t.Kind() != reflect.Struct {
				return "", false, fmt.Errorf("named scalar %s unsupported", t)
			}
			switch t.Kind() {
			case reflect.String:
				return "String", false, nil
			case reflect.Bool:
				return "Bool", false, nil
			case reflect.Int, reflect.Int64:
				if optional {
					return "", false, fmt.Errorf("optional integer unsupported")
				}
				return "Int64", false, nil
			case reflect.Pointer:
				if optional && t.Elem().Kind() == reflect.Bool && t.Elem().PkgPath() == "" {
					return "Bool", false, nil
				}
				return "", false, fmt.Errorf("unsupported pointer %s", t)
			case reflect.Slice:
				if !optional && t.Elem().Kind() == reflect.String && t.Elem().PkgPath() == "" {
					return "[String]", true, nil
				}
				if optional || t.Elem().Kind() != reflect.Struct || t.Elem() == timeType {
					return "", false, fmt.Errorf("unsupported slice %s", t)
				}
				if err := visit(t.Elem()); err != nil {
					return "", false, err
				}
				return "[" + t.Elem().Name() + "]", true, nil
			case reflect.Struct:
				if optional {
					return "", false, fmt.Errorf("optional struct unsupported")
				}
				if err := visit(t); err != nil {
					return "", false, err
				}
				return t.Name(), false, nil
			default:
				return "", false, fmt.Errorf("unsupported Swift kind %s (%s)", t.Kind(), t)
			}
		}
		visit = func(t reflect.Type) error {
			if t == nil {
				return fmt.Errorf("nil Swift type")
			}
			if t.Kind() != reflect.Struct || t.Name() == "" || !unicode.IsUpper(rune(t.Name()[0])) || !swiftIdentifier(t.Name()) || t.PkgPath() == "" || t.NumField() == 0 {
				return fmt.Errorf("unsupported Swift struct %s", t)
			}
			if t.Implements(marshal) || reflect.PointerTo(t).Implements(marshal) {
				return fmt.Errorf("custom JSON marshaler %s", t)
			}
			if active[t] {
				return fmt.Errorf("recursive Swift graph at %s", t)
			}
			if done[t] {
				return nil
			}
			for _, builtin := range []string{"String", "Bool", "Int64", "Decodable", "Equatable", "CodingKeys", "Decoder", "Foundation"} {
				if t.Name() == builtin {
					return fmt.Errorf("reserved Swift type %s", t.Name())
				}
			}
			if prior, ok := names[t.Name()]; ok && prior != t {
				return fmt.Errorf("colliding Swift type %s", t.Name())
			}
			names[t.Name()] = t
			if owner, ok := owners[t]; ok && owner != spec.ID {
				return fmt.Errorf("shared Swift type %s unsupported", t)
			}
			owners[t] = spec.ID
			active[t] = true
			st := swiftStruct{name: t.Name()}
			used := map[string]bool{}
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				tag, ok := f.Tag.Lookup("json")
				p := strings.Split(tag, ",")
				if f.PkgPath != "" || f.Anonymous || !ok || p[0] == "" || p[0] == "-" || len(p) > 2 || (len(p) == 2 && p[1] != "omitempty") {
					return fmt.Errorf("unsupported Swift field/tag %s.%s", t, f.Name)
				}
				name := swiftProperty(p[0])
				identifier, valid := swiftFieldIdentifier(name)
				if !valid || used[name] || strings.Contains(p[0], "__") || strings.HasPrefix(p[0], "_") || strings.HasSuffix(p[0], "_") {
					return fmt.Errorf("invalid or colliding Swift property %q", p[0])
				}
				used[name] = true
				optional := len(p) == 2
				// A SEPARATE "wire" tag (never read by encoding/json, so Go's
				// own marshal/unmarshal is untouched) opts a field into
				// tolerant-default decoding instead of the usual optional/
				// required split. Only "default" is recognized, and only
				// paired with the json tag's own `,omitempty` -- the field
				// must already be allowed to be ABSENT on the wire for a
				// defaulted decode to make sense.
				wireTag := f.Tag.Get("wire")
				wireDefault := wireTag == "default"
				if wireTag != "" && !wireDefault {
					return fmt.Errorf("unsupported wire tag %q on %s.%s", wireTag, t, f.Name)
				}
				if wireDefault && !optional {
					return fmt.Errorf("wire:\"default\" requires json \",omitempty\" on %s.%s", t, f.Name)
				}
				// Validate the TYPE as if required (wireDefault=false): the
				// Swift property itself stays non-optional, so the usual
				// optional-kind restrictions (no optional Int, no optional
				// struct, ...) do not apply here -- only the DECODE differs.
				base, nullable, err := fieldType(f.Type, optional && !wireDefault)
				if err != nil {
					return fmt.Errorf("%s.%s: %w", t, f.Name, err)
				}
				field := swiftField{name: identifier, wire: p[0], base: base, optional: optional && !wireDefault, nullable: nullable}
				if wireDefault {
					literal, err := swiftDefaultLiteral(base)
					if err != nil {
						return fmt.Errorf("%s.%s: %w", t, f.Name, err)
					}
					field.defaultLiteral = literal
				}
				st.fields = append(st.fields, field)
			}
			active[t] = false
			done[t] = true
			graph = append(graph, st)
			return nil
		}
		if err := visit(spec.Type); err != nil {
			return nil, err
		}
		graphs[filename] = graph
	}
	// All selected graphs have passed; only now construct the complete output.
	result := map[string][]byte{}
	for name, graph := range graphs {
		var b bytes.Buffer
		b.WriteString("// AUTO-GENERATED by internal/contract/gen -lang swift. Do not hand-edit.\nimport Foundation\n")
		for _, s := range graph {
			fmt.Fprintf(&b, "\npublic struct %s: Decodable, Equatable {\n", s.name)
			for _, f := range s.fields {
				suffix := ""
				if f.optional || f.nullable {
					suffix = "?"
				}
				fmt.Fprintf(&b, "    public let %s: %s%s\n", f.name, f.base, suffix)
			}
			b.WriteString("\n    private enum CodingKeys: String, CodingKey {\n")
			for _, f := range s.fields {
				fmt.Fprintf(&b, "        case %s = %s\n", f.name, strconv.Quote(f.wire))
			}
			b.WriteString("    }\n\n    public init(from decoder: Decoder) throws {\n        let values = try decoder.container(keyedBy: CodingKeys.self)\n")
			for _, f := range s.fields {
				switch {
				case f.defaultLiteral != "":
					fmt.Fprintf(&b, "        %s = values.contains(.%s) ? try values.decode(%s.self, forKey: .%s) : %s\n", f.name, f.name, f.base, f.name, f.defaultLiteral)
				case f.optional:
					fmt.Fprintf(&b, "        %s = values.contains(.%s) ? try values.decode(%s.self, forKey: .%s) : nil\n", f.name, f.name, f.base, f.name)
				default:
					typ := f.base
					if f.nullable {
						typ += "?"
					}
					fmt.Fprintf(&b, "        %s = try values.decode(%s.self, forKey: .%s)\n", f.name, typ, f.name)
				}
			}
			b.WriteString("    }\n}\n")
		}
		result[name] = b.Bytes()
	}
	return result, nil
}
