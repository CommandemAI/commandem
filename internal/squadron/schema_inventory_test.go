package squadron

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestSchemaStampFieldInventory(t *testing.T) {
	inventory, err := os.ReadFile(fmt.Sprintf("testdata/record-fields-v%d.txt", CurrentSchemaVersion))
	if err != nil {
		t.Fatal(err)
	}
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
	collect(reflect.TypeFor[Squadron]())
	var lines []string
	for _, line := range fields {
		lines = append(lines, line)
	}
	sort.Strings(lines)
	if got := strings.Join(lines, "\n") + "\n"; got != string(inventory) {
		t.Fatalf("stored field inventory drifted without a schema stamp; bump CurrentSchemaVersion and review v%d's migration\n%s", CurrentSchemaVersion, got)
	}
}
