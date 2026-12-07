package study

import (
	"fmt"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// idiomFormOf describes the form an Idiom's matched words take in a sentence:
// their surfaces in sentence order, and for each its morphological features in
// a fixed order and the gap before it, so a different inflection and a
// different arrangement both make a different form.
func idiomFormOf(tokens []analyzer.Token, matched []int) domain.StudyContextForm {
	var surfaces, features []string
	previous := -1
	for _, ordinal := range matched {
		if ordinal < 0 || ordinal >= len(tokens) {
			continue
		}
		token := tokens[ordinal]
		surfaces = append(surfaces, token.Surface)
		gap := 0
		if previous >= 0 {
			gap = ordinal - previous - 1
		}
		features = append(features, fmt.Sprintf("gap=%d;%s", gap, studyContextFormOf(tokens, int64(ordinal)).Features))
		previous = ordinal
	}
	return domain.StudyContextForm{Surface: strings.Join(surfaces, " "), Features: strings.Join(features, "|")}
}
