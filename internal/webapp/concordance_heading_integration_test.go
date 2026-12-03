//go:build integration

package webapp

import (
	"html"
	"regexp"
	"strings"
)

var (
	concordanceHeadingPattern = regexp.MustCompile(`(?s)<h2 id="concordance-summary"[^>]*>(.*?)</h2>`)
	htmlTagPattern            = regexp.MustCompile(`<[^>]*>`)
)

// concordanceHeadingText is the applied-lookup heading as a reader gets it: the
// text of the Concordance's results heading with its markup removed and its
// spacing collapsed, such as "Forms of gehen · verb".
func concordanceHeadingText(body string) string {
	match := concordanceHeadingPattern.FindStringSubmatch(body)
	if match == nil {
		return ""
	}
	text := html.UnescapeString(htmlTagPattern.ReplaceAllString(match[1], ""))
	return strings.Join(strings.Fields(text), " ")
}
