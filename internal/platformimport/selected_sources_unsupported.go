//go:build !darwin && !linux

package platformimport

type selectedSourceReader struct{}

func openSelectedSourceReader(string) (*selectedSourceReader, error) {
	return nil, selectedSourceError("platform")
}
func (*selectedSourceReader) close() {}
func (*selectedSourceReader) read(string, int) ([]byte, error) {
	return nil, selectedSourceError("platform")
}
func (*selectedSourceReader) recheck() error { return selectedSourceError("platform") }
func (*selectedSourceReader) digest() string { return "" }
func ReadPortablePreviewRequestFile(string) ([]byte, error) {
	return nil, selectedSourceError("platform")
}
