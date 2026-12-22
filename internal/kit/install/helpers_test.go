package install

import (
	"bytes"

	"tailchess/internal/kit/ui"
)

func newTestPrinter() *ui.Printer { return ui.New(&bytes.Buffer{}) }
