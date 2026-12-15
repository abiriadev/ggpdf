package folio_test

import (
	"testing"

	"github.com/abiriadev/ggpdf/folio"
	"github.com/abiriadev/ggpdf/internal/conformance"
)

func TestConformance(t *testing.T) { conformance.Run(t, folio.Open) }
