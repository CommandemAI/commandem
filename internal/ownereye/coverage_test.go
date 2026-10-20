package ownereye

import (
	"reflect"
	"testing"
)

func TestRenderSurfaceSpecs(t *testing.T) {
	first := RenderSurfaceSpecs()
	if len(first) == 0 || len(first[0].Args) == 0 {
		t.Fatal("nonalias control needs an actual catalog entry with arguments")
	}
	want := make([]RenderSurfaceSpec, len(first))
	for i, spec := range first {
		want[i] = RenderSurfaceSpec{Name: spec.Name, Args: append([]string(nil), spec.Args...)}
	}
	first[0].Name = "changed"
	first[0].Args[0] = "changed"
	first = append(first, RenderSurfaceSpec{Name: "extra"})
	if got := RenderSurfaceSpecs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("caller mutation changed later catalog = %#v", got)
	}
}
