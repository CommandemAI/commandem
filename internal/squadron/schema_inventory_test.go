package squadron

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// fieldInventory renders the stored-field inventory of root, one line per
// struct of this package: the text the committed testdata pins per schema.
func fieldInventory(t *testing.T, root reflect.Type) string {
	t.Helper()
	fields := make(map[reflect.Type]string)
	var collect func(reflect.Type)
	collect = func(typ reflect.Type) {
		if typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			elem := typ.Elem()
			if typ.Kind() == reflect.Slice && elem.Kind() == reflect.Struct &&
				elem.PkgPath() == reflect.TypeFor[Squadron]().PkgPath() && len(recordElementKey(elem)) == 0 {
				t.Errorf("stored %s elements need an identity for unknown field preservation", elem.Name())
			}
			collect(elem)
			return
		}
		if typ.Kind() != reflect.Struct || typ.PkgPath() != reflect.TypeFor[Squadron]().PkgPath() {
			return
		}
		if _, visited := fields[typ]; visited {
			return
		}
		fields[typ] = ""
		var names []string
		for name, fieldType := range recordJSONFields(typ) {
			names = append(names, name)
			collect(fieldType)
		}
		sort.Strings(names)
		fields[typ] = typ.Name() + ": " + strings.Join(names, ", ")
	}
	collect(root)
	var lines []string
	for _, line := range fields {
		lines = append(lines, line)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

func TestSchemaStampFieldInventory(t *testing.T) {
	inventory, err := os.ReadFile(fmt.Sprintf("testdata/record-fields-v%d.txt", CurrentSchemaVersion))
	if err != nil {
		t.Fatal(err)
	}
	if got := fieldInventory(t, reflect.TypeFor[Squadron]()); got != string(inventory) {
		t.Fatalf("stored field inventory drifted without a schema stamp; bump CurrentSchemaVersion and review v%d's migration\n%s", CurrentSchemaVersion, got)
	}
}

// Control (Mission m-004f079c, Stage 0): the inventory comparison must be able
// to fail. plantedRecord is a record with one stored field its pinned
// inventory does not declare; the comparison must flag it, and must not flag the
// same record when the field is declared (the known-good case).
type plantedRecord struct {
	Name       string `json:"name"`
	Undeclared string `json:"undeclared_field"`
}

func TestSchemaStampInventoryFlagsPlantedUndeclaredField(t *testing.T) {
	got := fieldInventory(t, reflect.TypeFor[plantedRecord]())
	if declared := "plantedRecord: name\n"; got == declared {
		t.Fatalf("a planted undeclared field was not detected; inventory %q matches the declaration without it", got)
	}
	if declared := "plantedRecord: name, undeclared_field\n"; got != declared {
		t.Fatalf("a fully declared record must match its inventory: got %q want %q", got, declared)
	}
}
