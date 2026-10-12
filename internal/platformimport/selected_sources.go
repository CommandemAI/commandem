package platformimport

import "sort"

// SelectedImport holds private caller-selected content in memory only. It must
// not be serialized as a CLI preview or retained as a raw-source archive.
type SelectedImport struct {
	Artifact      Artifact         `json:"-"`
	Sources       []SourceSnapshot `json:"-"`
	BindingDigest string           `json:"-"`
}

func selectedSourceError(category string) error { return invalid("source_"+category, "/sources") }

func ReadSelectedImport(sourceRoot, artifactPath string) (SelectedImport, error) {
	return readSelectedImport(sourceRoot, artifactPath, nil)
}

// afterRead is an in-package fixture seam for delivered batch-retarget controls.
// Public callers cannot install a callback or change the read-only behavior.
func readSelectedImport(sourceRoot, artifactPath string, afterRead func(string)) (SelectedImport, error) {
	reader, err := openSelectedSourceReader(sourceRoot)
	if err != nil {
		return SelectedImport{}, err
	}
	defer reader.close()
	raw, err := reader.read(artifactPath, MaxTotalBytes)
	if err != nil {
		return SelectedImport{}, err
	}
	if afterRead != nil {
		afterRead(artifactPath)
	}
	artifact, err := Decode(raw)
	if err != nil {
		return SelectedImport{}, selectedSourceError("artifact")
	}
	_, references := previewReferences(artifact)
	paths := make([]string, 0, len(references))
	for name := range references {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	result := SelectedImport{Artifact: artifact, Sources: make([]SourceSnapshot, 0, len(paths))}
	remaining := int64(MaxTotalBytes)
	for _, name := range paths {
		reference := references[name]
		if reference.Bytes <= 0 || reference.Bytes > remaining {
			return SelectedImport{}, selectedSourceError("bytes")
		}
		data, err := reader.read(name, int(reference.Bytes))
		if err != nil {
			return SelectedImport{}, err
		}
		if afterRead != nil {
			afterRead(name)
		}
		if int64(len(data)) != reference.Bytes {
			return SelectedImport{}, selectedSourceError("bytes")
		}
		if previewHash(data) != reference.SHA256 {
			return SelectedImport{}, selectedSourceError("hash")
		}
		remaining -= int64(len(data))
		result.Sources = append(result.Sources, SourceSnapshot{Path: name, Data: data})
	}
	if err := reader.recheck(); err != nil {
		return SelectedImport{}, err
	}
	result.BindingDigest = reader.digest()
	return result, nil
}
