package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMatrixIndexReasonsMatchContract(t *testing.T) {
	var v struct {
		Reasons []string `json:"matrix_index_reasons"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "matrix_index_reasons", []string{
		matrixReasonIndexMissing, matrixReasonRegistryChanged, matrixReasonSchemaMismatch,
		matrixReasonProjectionMissing, matrixReasonStale, matrixReasonCachedSnapshot, matrixReasonCachedOnly,
	}, v.Reasons)
}
