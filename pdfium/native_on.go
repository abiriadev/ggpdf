//go:build (linux || darwin || windows) && !android && !ios && (amd64 || arm64)

package pdfium

import "github.com/abiriadev/ggpdf/pdfium/internal/native"

// openNative opens the PDFium library at path, and returns what closes
// what was opened with it.
func openNative(path string) (calls, func(), error) {
	in, err := native.Open(path)
	if err != nil {
		return nil, nil, err
	}
	return in, func() { in.Close() }, nil
}
