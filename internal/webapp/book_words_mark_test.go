package webapp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func renderedBookWordRow(t *testing.T, html, lemma string) string {
	t.Helper()
	for _, row := range strings.Split(html, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+lemma+"&amp;upos=") || strings.Contains(row, "term="+lemma+"&upos=") {
			return row
		}
	}
	require.Failf(t, "row not rendered", "no row for %s in %s", lemma, html)
	return ""
}
