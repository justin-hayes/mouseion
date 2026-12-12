package classical

import (
	"fmt"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// PreparationError is a refused Classical preparation, whatever the source
// format. Code is one of the domain's stable preparation codes and is safe to
// print; Detail holds only ASCII diagnostics, never source text.
type PreparationError struct {
	Code   domain.BookPreparationCode
	Line   int
	Detail string
}

func (e *PreparationError) Error() string {
	message := "classical: preparation refused: " + string(e.Code)
	if e.Line > 0 {
		message += fmt.Sprintf(" (line %d)", e.Line)
	}
	if e.Detail != "" {
		message += ": " + e.Detail
	}
	return message
}
