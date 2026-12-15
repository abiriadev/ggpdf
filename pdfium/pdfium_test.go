package pdfium_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/abiriadev/ggpdf/internal/conformance"
	"github.com/abiriadev/ggpdf/pdfium"
)

func TestConformance(t *testing.T) {
	// Kept between runs, so that only the first compiles the engine.
	engine, err := pdfium.New(pdfium.Options{CacheDir: filepath.Join(os.TempDir(), "ggpdf-test-pdfium")})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	conformance.Run(t, engine.Open)
}
