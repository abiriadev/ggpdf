//go:build !((linux || darwin || windows) && !android && !ios && (amd64 || arm64))

package pdfium

import (
	"fmt"
	"runtime"
)

// openNative fails: PDFium is not run natively on this system.
func openNative(string) (calls, func(), error) {
	return nil, nil, fmt.Errorf("PDFium is not run natively on %s/%s", runtime.GOOS, runtime.GOARCH)
}
