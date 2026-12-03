//go:build !darwin

package laneid

func observeDarwinAncestors() []processAncestor { return nil }

func darwinProcessBirth(int) string { return "" }

func observeDarwinRows() map[int]processRow { return nil }
