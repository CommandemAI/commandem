//go:build !darwin

package laneid

func observeDarwinAncestors() []processAncestor { return nil }

func darwinProcessBirth(int) string { return "" }

func darwinLiveBirths() map[int]string { return nil }

func observeDarwinRows() map[int]processRow { return nil }
