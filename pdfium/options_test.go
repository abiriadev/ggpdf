package pdfium

import (
	"os"
	"path/filepath"
)

// testOptions are the options of a test's engine: the WebAssembly build,
// its compiled code kept between runs, or with GGPDF_PDFIUM_LIBRARY set,
// the native library it names, so that every test runs on either.
func testOptions() Options {
	return Options{
		CacheDir: filepath.Join(os.TempDir(), "ggpdf-test-pdfium"),
		Library:  os.Getenv("GGPDF_PDFIUM_LIBRARY"),
	}
}

// TestOptions is testOptions, for the tests outside the package.
var TestOptions = testOptions
