package agentdef

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"
)

// Format names the encoding, not a distinct definition schema.
type Format string

const (
	FormatTOML    Format = "toml"
	FormatYAML    Format = "yaml"
	FormatJSON    Format = "json"
	codecMaxDepth        = 128
)

// Decode checks the source's scalar types before applying the shared validator.
// Unknown fields are admitted as data. Format-preserving edits must retain the
// source document separately; encoding a Definition does not preserve comments.
func Decode(data []byte, format Format) (Definition, error) {
	raw, node, err := decodeObject(data, format)
	if err != nil {
		return Definition{}, err
	}
	t := reflect.TypeOf(Definition{})
	if node != nil {
		err = checkYAMLType(node, t, "", 0)
	} else {
		err = checkScalarTypes(raw, t, "", 0)
	}
	if err != nil {
		return Definition{}, fmt.Errorf("agent definition: %w", err)
	}
	normalized, err := normalizeObject(raw)
	if err != nil {
		return Definition{}, err
	}
	wire, err := json.Marshal(normalized)
	if err != nil {
		return Definition{}, fmt.Errorf("agent definition: %w", err)
	}
	var def Definition
	dec := json.NewDecoder(bytes.NewReader(wire))
	dec.UseNumber()
	if err := dec.Decode(&def); err != nil {
		return Definition{}, fmt.Errorf("agent definition: %w", err)
	}
	if err := Validate(def); err != nil {
		return Definition{}, err
	}
	return def, nil
}

// Encode emits one canonical schema in the requested encoding. It creates new
// bytes; it is not the source-document edit API.
func Encode(def Definition, format Format) ([]byte, error) {
	if err := writableVersion(def); err != nil {
		return nil, err
	}
	if err := Validate(def); err != nil {
		return nil, err
	}
	obj, err := definitionObject(reflect.ValueOf(def), 0)
	if err != nil {
		return nil, err
	}
	return EncodeObject(obj.(map[string]any), format)
}

// The public JSON tags omit empty optional collections. A portable definition
// codec must preserve nonnil [] and {} so decoding and encoding a model remains
// deep-equal. Nil optional collections are omitted because TOML has no null.
func definitionObject(value reflect.Value, depth int) (any, error) {
	if depth > codecMaxDepth {
		return nil, fmt.Errorf("agent definition nesting exceeds %d", codecMaxDepth)
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil, nil
		}
		return definitionObject(value.Elem(), depth+1)
	}
	if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
		if value.Kind() == reflect.Slice && value.IsNil() {
			return nil, nil
		}
		array := make([]any, value.Len())
		for i := range array {
			element, err := definitionObject(value.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			array[i] = element
		}
		return array, nil
	}
	if value.Kind() != reflect.Struct {
		return value.Interface(), nil
	}
	object := make(map[string]any)
	t := value.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		parts := strings.Split(field.Tag.Get("json"), ",")
		if field.PkgPath != "" || parts[0] == "" || parts[0] == "-" {
			continue
		}
		omit := false
		for _, option := range parts[1:] {
			if option == "omitempty" {
				omit = true
			}
		}
		v := value.Field(i)
		if omit && omitDefinitionField(v) {
			continue
		}
		encoded, err := definitionObject(v, depth+1)
		if err != nil {
			return nil, err
		}
		object[parts[0]] = encoded
	}
	return object, nil
}

func omitDefinitionField(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Interface:
		return value.IsNil()
	case reflect.String:
		return value.Len() == 0
	case reflect.Bool:
		return !value.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return value.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return value.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return value.Float() == 0
	default:
		return false
	}
}

// DecodeObject provides the JSON-compatible wire layer used by importers.
// Numbers retain their exact decimal value as json.Number. Absence, null and
// empty arrays remain distinct; non-JSON YAML/TOML values are refused.
func DecodeObject(data []byte, format Format) (map[string]any, error) {
	raw, _, err := decodeObject(data, format)
	if err != nil {
		return nil, err
	}
	return normalizeObject(raw)
}

// EncodeObject never converts unknown numeric data through float64 for JSON or
// YAML. TOML cannot represent null or arbitrary-precision numbers and refuses
// those values rather than dropping or rounding them.
func EncodeObject(obj map[string]any, format Format) ([]byte, error) {
	if obj == nil {
		return nil, fmt.Errorf("agent object must be a mapping")
	}
	normalized, err := normalizeObject(obj)
	if err != nil {
		return nil, err
	}
	var out []byte
	switch format {
	case FormatJSON:
		out, err = json.MarshalIndent(normalized, "", "  ")
		if err == nil {
			out = append(out, '\n')
		}
	case FormatYAML:
		var n *yaml.Node
		n, err = objectYAMLNode(normalized, 0)
		if err == nil {
			var b bytes.Buffer
			e := yaml.NewEncoder(&b)
			e.SetIndent(2)
			err = e.Encode(n)
			closeErr := e.Close()
			if err == nil {
				err = closeErr
			}
			out = b.Bytes()
		}
	case FormatTOML:
		var v any
		v, err = tomlValue(normalized, "", 0)
		if err == nil {
			var b bytes.Buffer
			err = toml.NewEncoder(&b).Encode(v)
			out = b.Bytes()
		}
	default:
		return nil, fmt.Errorf("unsupported agent encoding %q", format)
	}
	if err != nil {
		return nil, fmt.Errorf("encode %s agent object: %w", format, err)
	}
	if len(out) > MaxFileBytes {
		return nil, fmt.Errorf("agent definition exceeds %d bytes", MaxFileBytes)
	}
	return out, nil
}

// DetectFormat recognizes supported file extensions, including both YAML forms.
func DetectFormat(filename string) (Format, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".toml":
		return FormatTOML, nil
	case ".yaml", ".yml":
		return FormatYAML, nil
	case ".json":
		return FormatJSON, nil
	default:
		return "", fmt.Errorf("unsupported agent file extension %q", filepath.Ext(filename))
	}
}

// ResolveSource refuses a same-slug collision even when both files use YAML.
// It inventories before selecting; it never chooses the first matching format.
func ResolveSource(dir, slug string) (string, Format, error) {
	if !IsSlug(slug) {
		return "", "", fmt.Errorf("invalid agent slug %q", slug)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", fmt.Errorf("read agent directory: %w", err)
	}
	var paths []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.TrimSuffix(name, filepath.Ext(name)) != slug {
			continue
		}
		if _, err := DetectFormat(name); err == nil {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	if len(paths) == 0 {
		return "", "", fmt.Errorf("agent %q: %w", slug, os.ErrNotExist)
	}
	if len(paths) != 1 {
		sort.Strings(paths)
		return "", "", fmt.Errorf("ambiguous agent slug %q: %s; keep one definition file", slug, strings.Join(paths, ", "))
	}
	info, err := os.Lstat(paths[0])
	if err != nil {
		return "", "", fmt.Errorf("inspect agent source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("agent source %q is not a regular file", paths[0])
	}
	format, _ := DetectFormat(paths[0])
	return paths[0], format, nil
}

func decodeObject(data []byte, format Format) (map[string]any, *yaml.Node, error) {
	if len(data) > MaxFileBytes {
		return nil, nil, fmt.Errorf("agent definition exceeds %d bytes", MaxFileBytes)
	}
	switch format {
	case FormatJSON:
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		v, err := decodeJSONValue(d, 0)
		if err != nil {
			return nil, nil, fmt.Errorf("decode JSON agent object: %w", err)
		}
		if _, err := d.Token(); err != io.EOF {
			return nil, nil, fmt.Errorf("JSON agent object must contain exactly one document")
		}
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("JSON agent object must be a mapping")
		}
		return obj, nil, nil
	case FormatTOML:
		var obj map[string]any
		if _, err := toml.Decode(string(data), &obj); err != nil {
			return nil, nil, fmt.Errorf("decode TOML agent object: %w", err)
		}
		if obj == nil {
			obj = map[string]any{}
		}
		return obj, nil, nil
	case FormatYAML:
		var doc yaml.Node
		d := yaml.NewDecoder(bytes.NewReader(data))
		if err := d.Decode(&doc); err != nil {
			return nil, nil, fmt.Errorf("decode YAML agent object: %w", err)
		}
		var extra yaml.Node
		if err := d.Decode(&extra); err != io.EOF {
			return nil, nil, fmt.Errorf("YAML agent object must contain exactly one document")
		}
		if len(doc.Content) != 1 {
			return nil, nil, fmt.Errorf("YAML agent object must be a mapping")
		}
		n := doc.Content[0]
		v, err := yamlNodeValue(n, map[*yaml.Node]bool{}, 0)
		if err != nil {
			return nil, nil, fmt.Errorf("decode YAML agent object: %w", err)
		}
		// Decode through the real parser's node API. Decoding again into any
		// would coerce exact numeric nodes through native integer/float limits.
		// The shared expansion budget and active-node set bound alias traversal.
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("YAML agent object must be a mapping")
		}
		return obj, n, nil
	default:
		return nil, nil, fmt.Errorf("unsupported agent encoding %q", format)
	}
}

func decodeJSONValue(d *json.Decoder, depth int) (any, error) {
	if depth > codecMaxDepth {
		return nil, fmt.Errorf("agent object nesting exceeds %d", codecMaxDepth)
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	switch delim {
	case '{':
		obj := make(map[string]any)
		for d.More() {
			keyToken, err := d.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, fmt.Errorf("object key is not a string")
			}
			if _, exists := obj[key]; exists {
				return nil, fmt.Errorf("duplicate object key %q", key)
			}
			value, err := decodeJSONValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			obj[key] = value
		}
		if _, err := d.Token(); err != nil {
			return nil, err
		}
		return obj, nil
	case '[':
		array := make([]any, 0)
		for d.More() {
			value, err := decodeJSONValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err := d.Token(); err != nil {
			return nil, err
		}
		return array, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
}

type yamlDecodeBudget struct{ used int }

func (b *yamlDecodeBudget) take(cost int) error {
	if cost > MaxFileBytes-b.used {
		return fmt.Errorf("expanded YAML agent object exceeds %d value/byte units", MaxFileBytes)
	}
	b.used += cost
	return nil
}

func yamlNodeValue(n *yaml.Node, active map[*yaml.Node]bool, depth int) (any, error) {
	return yamlValueBounded(n, active, &yamlDecodeBudget{}, depth)
}

func yamlValueBounded(n *yaml.Node, active map[*yaml.Node]bool, budget *yamlDecodeBudget, depth int) (any, error) {
	if n == nil || depth > codecMaxDepth {
		return nil, fmt.Errorf("agent object nesting exceeds %d", codecMaxDepth)
	}
	if err := budget.take(len(n.Value) + 1); err != nil {
		return nil, err
	}
	if active[n] {
		return nil, fmt.Errorf("cyclic YAML alias")
	}
	active[n] = true
	defer delete(active, n)
	if n.Kind == yaml.AliasNode {
		return yamlValueBounded(n.Alias, active, budget, depth+1)
	}
	switch n.Kind {
	case yaml.MappingNode:
		if n.ShortTag() != "!!map" {
			return nil, fmt.Errorf("YAML mapping tag %q has no JSON representation", n.ShortTag())
		}
		obj := make(map[string]any)
		seen := make(map[string]bool)
		var merges []*yaml.Node
		for i := 0; i < len(n.Content); i += 2 {
			key, value := n.Content[i], n.Content[i+1]
			if err := budget.take(len(key.Value) + 2); err != nil {
				return nil, err
			}
			if key.Kind != yaml.ScalarNode || (key.ShortTag() != "!!str" && key.ShortTag() != "!!merge") {
				return nil, fmt.Errorf("YAML mapping key at line %d must be a string", key.Line)
			}
			if seen[key.Value] {
				return nil, fmt.Errorf("duplicate YAML mapping key %q at line %d", key.Value, key.Line)
			}
			seen[key.Value] = true
			if key.ShortTag() == "!!merge" {
				merges = append(merges, value)
				continue
			}
			v, err := yamlValueBounded(value, active, budget, depth+1)
			if err != nil {
				return nil, err
			}
			obj[key.Value] = v
		}
		for _, merge := range merges {
			if _, err := yamlMergeParts(merge); err != nil {
				return nil, err
			}
			v, err := yamlValueBounded(merge, active, budget, depth+1)
			if err != nil {
				return nil, err
			}
			parts := []any{v}
			if values, ok := v.([]any); ok {
				parts = values
			}
			for _, part := range parts {
				mapping, ok := part.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("YAML merge must refer to a mapping")
				}
				for key, value := range mapping {
					if _, exists := obj[key]; !exists {
						obj[key] = value
					}
				}
			}
		}
		return obj, nil
	case yaml.SequenceNode:
		if n.ShortTag() != "!!seq" {
			return nil, fmt.Errorf("YAML sequence tag %q has no JSON representation", n.ShortTag())
		}
		array := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			value, err := yamlValueBounded(child, active, budget, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		return array, nil
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str":
			return n.Value, nil
		case "!!null":
			var value any
			if err := n.Decode(&value); err != nil {
				return nil, err
			}
			return nil, nil
		case "!!bool":
			var b bool
			if err := n.Decode(&b); err != nil {
				return nil, err
			}
			return b, nil
		case "!!int":
			i, ok := new(big.Int).SetString(strings.ReplaceAll(n.Value, "_", ""), 0)
			if !ok {
				return nil, fmt.Errorf("invalid YAML integer at line %d", n.Line)
			}
			return json.Number(i.String()), nil
		case "!!float":
			value, err := yamlFloatLexeme(n.Value)
			if err != nil {
				// Explicit !!float may use a YAML integer spelling. Preserve
				// its exact numeric value instead of forcing a native float.
				if integer, ok := new(big.Int).SetString(strings.ReplaceAll(n.Value, "_", ""), 0); ok {
					return json.Number(integer.String()), nil
				}
				return nil, fmt.Errorf("YAML number at line %d has no JSON numeric representation", n.Line)
			}
			if !json.Valid([]byte(value)) {
				return nil, fmt.Errorf("YAML number at line %d has no JSON numeric representation", n.Line)
			}
			return json.Number(value), nil
		default:
			return nil, fmt.Errorf("YAML scalar tag %q at line %d has no JSON representation", n.ShortTag(), n.Line)
		}
	default:
		return nil, fmt.Errorf("unsupported YAML node at line %d", n.Line)
	}
}

var decimalPattern = regexp.MustCompile(`^(-?)([0-9]+)(?:\.([0-9]+))?(?:[eE]([+-]?[0-9]+))?$`)
var plainNumericPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)
var yamlDecimalPattern = regexp.MustCompile(`^([+-]?)([0-9]*)(?:\.([0-9]*))?(?:[eE]([+-]?[0-9]+))?$`)

func yamlFloatLexeme(value string) (string, error) {
	value = strings.ReplaceAll(value, "_", "")
	parts := yamlDecimalPattern.FindStringSubmatch(value)
	if parts == nil || (parts[2] == "" && parts[3] == "") {
		return "", fmt.Errorf("non-decimal YAML number")
	}
	integer := strings.TrimLeft(parts[2], "0")
	if integer == "" {
		integer = "0"
	}
	sign := parts[1]
	if sign == "+" {
		sign = ""
	}
	result := sign + integer
	if strings.Contains(value, ".") {
		fraction := parts[3]
		if fraction == "" {
			fraction = "0"
		}
		result += "." + fraction
	}
	if parts[4] != "" {
		result += "e" + parts[4]
	}
	return result, nil
}

func canonicalNumber(value string) (json.Number, error) {
	if !json.Valid([]byte(value)) {
		return "", fmt.Errorf("invalid JSON number %q", value)
	}
	parts := decimalPattern.FindStringSubmatch(value)
	if parts == nil {
		return "", fmt.Errorf("invalid JSON number %q", value)
	}
	exponent := int64(0)
	if parts[4] != "" {
		var err error
		exponent, err = strconv.ParseInt(parts[4], 10, 64)
		if err != nil {
			return json.Number(value), nil
		}
	}
	if exponent < math.MinInt64+int64(len(parts[3])) {
		return json.Number(value), nil
	}
	exponent -= int64(len(parts[3]))
	digits := strings.TrimLeft(parts[2]+parts[3], "0")
	if digits == "" {
		return json.Number("0"), nil
	}
	trimmed := strings.TrimRight(digits, "0")
	removed := int64(len(digits) - len(trimmed))
	if exponent > math.MaxInt64-removed {
		return json.Number(value), nil
	}
	exponent += removed
	digits = trimmed
	sign := parts[1]
	if exponent > math.MaxInt64-int64(len(digits)) {
		return json.Number(value), nil
	}
	point := int64(len(digits)) + exponent
	// Match encoding/json's decimal thresholds, while retaining every exact
	// input digit. This also matches A1's TOML -> JSON UseNumber normalization.
	if point > 0 && point <= 21 {
		if exponent >= 0 {
			return json.Number(sign + digits + strings.Repeat("0", int(exponent))), nil
		}
		return json.Number(sign + digits[:point] + "." + digits[point:]), nil
	}
	if point <= 0 && point > -6 {
		return json.Number(sign + "0." + strings.Repeat("0", int(-point)) + digits), nil
	}
	mantissa := digits[:1]
	if len(digits) > 1 {
		mantissa += "." + digits[1:]
	}
	scientific := point - 1
	exponentText := strconv.FormatInt(scientific, 10)
	if scientific >= 0 {
		exponentText = "+" + exponentText
	}
	return json.Number(sign + mantissa + "e" + exponentText), nil
}

func normalizeObject(obj map[string]any) (map[string]any, error) {
	v, err := normalizeValue(obj, 0)
	if err != nil {
		return nil, fmt.Errorf("agent object: %w", err)
	}
	return v.(map[string]any), nil
}

func normalizeValue(value any, depth int) (any, error) {
	if depth > codecMaxDepth {
		return nil, fmt.Errorf("agent object nesting exceeds %d", codecMaxDepth)
	}
	if number, ok := value.(json.Number); ok {
		return canonicalNumber(string(number))
	}
	if value == nil {
		return nil, nil
	}
	r := reflect.ValueOf(value)
	switch r.Kind() {
	case reflect.Map:
		if r.IsNil() {
			return nil, nil
		}
		if r.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("object key is not a string")
		}
		obj := make(map[string]any, r.Len())
		iter := r.MapRange()
		for iter.Next() {
			v, err := normalizeValue(iter.Value().Interface(), depth+1)
			if err != nil {
				return nil, err
			}
			obj[iter.Key().String()] = v
		}
		return obj, nil
	case reflect.Slice, reflect.Array:
		if r.Kind() == reflect.Slice && r.IsNil() {
			return nil, nil
		}
		array := make([]any, r.Len())
		for i := range array {
			v, err := normalizeValue(r.Index(i).Interface(), depth+1)
			if err != nil {
				return nil, err
			}
			array[i] = v
		}
		return array, nil
	case reflect.String:
		return r.String(), nil
	case reflect.Bool:
		return r.Bool(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return json.Number(strconv.FormatInt(r.Int(), 10)), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return json.Number(strconv.FormatUint(r.Uint(), 10)), nil
	case reflect.Float32, reflect.Float64:
		f := r.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("non-finite numeric value")
		}
		return canonicalNumber(strconv.FormatFloat(f, 'g', -1, r.Type().Bits()))
	default:
		return nil, fmt.Errorf("scalar type %T has no JSON representation", value)
	}
}

func fieldTypes(t reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if f.PkgPath == "" && tag != "-" && tag != "" {
			fields[tag] = f.Type
		}
	}
	return fields
}

// Match the final JSON struct decoder's case-insensitive field binding before
// type admission. An object may name a known field once; arbitrary map keys
// are not schema fields and retain their original spelling.
func resolvedFieldTypes(t reflect.Type, path string, keys []string) (map[string]reflect.Type, error) {
	fields := fieldTypes(t)
	resolved := make(map[string]reflect.Type)
	seen := make(map[string]bool)
	for _, key := range keys {
		canonical := key
		ft, found := fields[key]
		if !found {
			for name, candidate := range fields {
				if strings.EqualFold(key, name) {
					if found {
						return nil, fmt.Errorf("ambiguous schema field at %s", fieldPath(path, key))
					}
					canonical, ft, found = name, candidate, true
				}
			}
		}
		if !found {
			continue
		}
		if seen[canonical] {
			return nil, fmt.Errorf("multiple keys bind the same field %s", fieldPath(path, canonical))
		}
		seen[canonical] = true
		resolved[key] = ft
	}
	return resolved, nil
}

func fieldPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func checkScalarTypes(value any, t reflect.Type, path string, depth int) error {
	if depth > codecMaxDepth {
		return fmt.Errorf("agent definition nesting exceeds %d", codecMaxDepth)
	}
	if t.Kind() == reflect.Interface {
		return nil
	}
	if t.Kind() == reflect.Pointer {
		if value == nil {
			return nil
		}
		return checkScalarTypes(value, t.Elem(), path, depth+1)
	}
	if value == nil {
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			return nil
		}
		return fmt.Errorf("%s must be %s, not null", path, t.Kind())
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s must be an object", path)
		}
		keys := make([]string, 0, len(obj))
		for key := range obj {
			keys = append(keys, key)
		}
		fields, err := resolvedFieldTypes(t, path, keys)
		if err != nil {
			return err
		}
		for key, value := range obj {
			if ft, ok := fields[key]; ok {
				if err := checkScalarTypes(value, ft, fieldPath(path, key), depth+1); err != nil {
					return err
				}
			}
		}
	case reflect.Map:
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s must be an object", path)
		}
		for key, value := range obj {
			if err := checkScalarTypes(value, t.Elem(), fieldPath(path, key), depth+1); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		r := reflect.ValueOf(value)
		if r.Kind() != reflect.Slice && r.Kind() != reflect.Array {
			return fmt.Errorf("%s must be an array", path)
		}
		for i := 0; i < r.Len(); i++ {
			if err := checkScalarTypes(r.Index(i).Interface(), t.Elem(), fmt.Sprintf("%s[%d]", path, i), depth+1); err != nil {
				return err
			}
		}
	case reflect.String:
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s must be a string", path)
		}
	case reflect.Bool:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be a boolean", path)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		switch v := value.(type) {
		case json.Number:
			if strings.ContainsAny(string(v), ".eE") {
				return fmt.Errorf("%s must be an integer", path)
			}
			if _, err := v.Int64(); err != nil {
				return fmt.Errorf("%s integer is out of range", path)
			}
		case int64, int, int32:
		default:
			return fmt.Errorf("%s must be an integer", path)
		}
	default:
		return fmt.Errorf("unsupported agent schema kind %s at %s", t.Kind(), path)
	}
	return nil
}

func quotedYAMLStyle(n *yaml.Node) bool {
	return n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle|yaml.TaggedStyle) != 0
}
func ambiguousYAMLString(n *yaml.Node) bool {
	if n.Kind != yaml.ScalarNode || quotedYAMLStyle(n) {
		return false
	}
	switch strings.ToLower(n.Value) {
	case "y", "yes", "n", "no", "on", "off", "true", "false", "null", "~":
		return true
	}
	return n.ShortTag() != "!!str" || plainNumericPattern.MatchString(n.Value)
}

func checkYAMLType(n *yaml.Node, t reflect.Type, path string, depth int) error {
	if n == nil || depth > codecMaxDepth {
		return fmt.Errorf("agent definition nesting exceeds %d", codecMaxDepth)
	}
	if n.Kind == yaml.AliasNode {
		return checkYAMLType(n.Alias, t, path, depth+1)
	}
	if t.Kind() == reflect.Interface {
		return nil
	}
	if t.Kind() == reflect.Pointer {
		if n.ShortTag() == "!!null" {
			return nil
		}
		return checkYAMLType(n, t.Elem(), path, depth+1)
	}
	if t.Kind() == reflect.String {
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" || ambiguousYAMLString(n) {
			return fmt.Errorf("%s must be a YAML string; quote the value as %s", path, strconv.Quote(n.Value))
		}
		return nil
	}
	if t.Kind() == reflect.Struct && ambiguousYAMLString(n) {
		return fmt.Errorf("%s must be an object; ambiguous YAML scalar %q must be quoted as %s when used in a string field", path, n.Value, strconv.Quote(n.Value))
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		if n.Kind != yaml.MappingNode {
			if t.Kind() == reflect.Map && n.ShortTag() == "!!null" {
				return nil
			}
			return fmt.Errorf("%s must be an object", path)
		}
		nodes, err := yamlFieldNodes(n, map[*yaml.Node]bool{}, depth+1)
		if err != nil {
			return err
		}
		fields := map[string]reflect.Type{}
		if t.Kind() == reflect.Struct {
			keys := make([]string, 0, len(nodes))
			for key := range nodes {
				keys = append(keys, key)
			}
			fields, err = resolvedFieldTypes(t, path, keys)
			if err != nil {
				return err
			}
		}
		for key, value := range nodes {
			ft, ok := fields[key]
			if t.Kind() == reflect.Map {
				ft = t.Elem()
				ok = true
			}
			if ok {
				if err := checkYAMLType(value, ft, fieldPath(path, key), depth+1); err != nil {
					return err
				}
			}
		}
	case reflect.Slice, reflect.Array:
		if n.ShortTag() == "!!null" {
			return nil
		}
		if n.Kind != yaml.SequenceNode {
			return fmt.Errorf("%s must be an array", path)
		}
		for i, value := range n.Content {
			if err := checkYAMLType(value, t.Elem(), fmt.Sprintf("%s[%d]", path, i), depth+1); err != nil {
				return err
			}
		}
	case reflect.Bool:
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!bool" {
			return fmt.Errorf("%s must be a YAML boolean", path)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!int" {
			return fmt.Errorf("%s must be a YAML integer", path)
		}
	default:
		return fmt.Errorf("unsupported agent schema kind %s at %s", t.Kind(), path)
	}
	return nil
}

// Retain each value's original node when resolving merges. Rechecking only a
// decoded string would lose the distinction between bare no and quoted "no".
func yamlFieldNodes(n *yaml.Node, active map[*yaml.Node]bool, depth int) (map[string]*yaml.Node, error) {
	if n == nil || depth > codecMaxDepth {
		return nil, fmt.Errorf("agent object nesting exceeds %d", codecMaxDepth)
	}
	if active[n] {
		return nil, fmt.Errorf("cyclic YAML alias")
	}
	active[n] = true
	defer delete(active, n)
	if n.Kind == yaml.AliasNode {
		return yamlFieldNodes(n.Alias, active, depth+1)
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("YAML merge must refer to a mapping")
	}
	fields := make(map[string]*yaml.Node)
	var merges []*yaml.Node
	for i := 0; i < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if key.ShortTag() == "!!merge" {
			merges = append(merges, value)
		} else {
			fields[key.Value] = value
		}
	}
	for _, merge := range merges {
		parts, err := yamlMergeParts(merge)
		if err != nil {
			return nil, err
		}
		for _, part := range parts {
			inherited, err := yamlFieldNodes(part, active, depth+1)
			if err != nil {
				return nil, err
			}
			for key, value := range inherited {
				if _, exists := fields[key]; !exists {
					fields[key] = value
				}
			}
		}
	}
	return fields, nil
}

// Mirror the parser's merge-node contract: a sequence is supported directly;
// an alias may target a mapping, and sequence elements are maps or map aliases.
func yamlMergeParts(node *yaml.Node) ([]*yaml.Node, error) {
	validMap := func(n *yaml.Node) bool {
		return n != nil && (n.Kind == yaml.MappingNode || (n.Kind == yaml.AliasNode && n.Alias != nil && n.Alias.Kind == yaml.MappingNode))
	}
	if validMap(node) {
		return []*yaml.Node{node}, nil
	}
	if node != nil && node.Kind == yaml.SequenceNode {
		for _, part := range node.Content {
			if !validMap(part) {
				return nil, fmt.Errorf("YAML merge sequence elements must be mappings or mapping aliases")
			}
		}
		return node.Content, nil
	}
	return nil, fmt.Errorf("YAML merge must refer to a mapping or a direct sequence of mappings")
}

func objectYAMLNode(value any, depth int) (*yaml.Node, error) {
	if depth > codecMaxDepth {
		return nil, fmt.Errorf("agent object nesting exceeds %d", codecMaxDepth)
	}
	switch v := value.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	case string:
		n := &yaml.Node{}
		n.SetString(v)
		if ambiguousYAMLString(n) {
			n.Style = yaml.DoubleQuotedStyle
		}
		return n, nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}, nil
	case json.Number:
		tag := "!!int"
		if strings.ContainsAny(string(v), ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: string(v)}, nil
	case map[string]any:
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			child, err := objectYAMLNode(v[key], depth+1)
			if err != nil {
				return nil, err
			}
			k := &yaml.Node{}
			k.SetString(key)
			n.Content = append(n.Content, k, child)
		}
		return n, nil
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, value := range v {
			child, err := objectYAMLNode(value, depth+1)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, child)
		}
		return n, nil
	default:
		return nil, fmt.Errorf("unsupported YAML value %T", value)
	}
}

func tomlValue(value any, path string, depth int) (any, error) {
	if depth > codecMaxDepth {
		return nil, fmt.Errorf("agent object nesting exceeds %d", codecMaxDepth)
	}
	switch v := value.(type) {
	case nil:
		return nil, fmt.Errorf("%s null has no TOML representation", path)
	case string, bool:
		return v, nil
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, nil
		}
		f, err := v.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("%s number exceeds TOML numeric range", path)
		}
		roundtrip, err := canonicalNumber(strconv.FormatFloat(f, 'g', -1, 64))
		if err != nil || roundtrip != v {
			return nil, fmt.Errorf("%s number cannot be represented exactly by TOML", path)
		}
		return f, nil
	case map[string]any:
		obj := make(map[string]any, len(v))
		for key, value := range v {
			converted, err := tomlValue(value, fieldPath(path, key), depth+1)
			if err != nil {
				return nil, err
			}
			obj[key] = converted
		}
		return obj, nil
	case []any:
		array := make([]any, len(v))
		for i, value := range v {
			converted, err := tomlValue(value, fmt.Sprintf("%s[%d]", path, i), depth+1)
			if err != nil {
				return nil, err
			}
			array[i] = converted
		}
		return array, nil
	default:
		return nil, fmt.Errorf("%s value %T has no TOML representation", path, value)
	}
}
