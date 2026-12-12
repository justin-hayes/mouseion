package testutil

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// CoNLLUDocument is a parsed CoNLL-U file. Comment lines attach to the
// sentence that follows them, so a file header sits in the first sentence's
// comments.
type CoNLLUDocument struct {
	Sentences []CoNLLUSentence
}

// CoNLLUSentence is one sentence block: its comment lines in order and its
// token lines, which may be words, multiword-token ranges and empty nodes.
type CoNLLUSentence struct {
	Comments []string
	Lines    []CoNLLULine
}

// CoNLLULine kinds.
const (
	CoNLLUWord  = "word"
	CoNLLURange = "range"
	CoNLLUEmpty = "empty"
)

// CoNLLULine is one token line of ten columns. Head is -1 when the column is
// "_" (a range line or an empty node); Misc is the key=value pairs of MISC.
type CoNLLULine struct {
	Kind   string
	ID     string
	Form   string
	Lemma  string
	UPOS   domain.UPOS
	XPOS   string
	Feats  string
	Head   int
	DepRel string
	Deps   string
	Misc   map[string]string
}

// Comment returns the value of the sentence's "# key = value" comment and
// whether it is present.
func (s CoNLLUSentence) Comment(key string) (string, bool) {
	prefix := "# " + key + " = "
	for _, comment := range s.Comments {
		if value, ok := strings.CutPrefix(comment, prefix); ok {
			return value, true
		}
	}
	return "", false
}

// Words returns the sentence's word lines, in order, without ranges or empty
// nodes.
func (s CoNLLUSentence) Words() []CoNLLULine {
	var words []CoNLLULine
	for _, line := range s.Lines {
		if line.Kind == CoNLLUWord {
			words = append(words, line)
		}
	}
	return words
}

// LineIDs returns the IDs of the sentence's token lines in file order.
func (s CoNLLUSentence) LineIDs() []string {
	ids := make([]string, len(s.Lines))
	for index, line := range s.Lines {
		ids[index] = line.ID
	}
	return ids
}

var (
	conlluRangeID = regexp.MustCompile(`^([1-9]\d*)-([1-9]\d*)$`)
	conlluEmptyID = regexp.MustCompile(`^(\d+)\.([1-9]\d*)$`)
)

// ParseCoNLLU parses a CoNLL-U file and fails the test on any breach of the
// format rules: ten tab-separated columns on every token line, word IDs
// counting 1..n, a range line followed by exactly the words it spans, empty
// nodes numbered k=1.. after the word they follow with "_" for HEAD and DEPREL
// and a DEPS of their own, every DEPS entry naming 0 or the ID of a word or
// empty node in its sentence, and every word's HEAD being 0 or the ID of a word
// in its sentence. A file's "# syntax" header decides the rest: an absent run
// writes "_" for every HEAD and DEPREL, and a ud run's relations match the
// Universal Dependencies pattern. A native_agdt run's relations are the
// source's own and are not checked, because the header names the scheme.
func ParseCoNLLU(t *testing.T, text string) CoNLLUDocument {
	t.Helper()
	require.True(t, strings.HasSuffix(text, "\n"), "a CoNLL-U file ends with a newline")
	var document CoNLLUDocument
	var sentence CoNLLUSentence
	syntax := ""
	flush := func() {
		if len(sentence.Lines) == 0 {
			return
		}
		if len(document.Sentences) == 0 {
			var ok bool
			syntax, ok = sentence.Comment("syntax")
			require.True(t, ok, "the file header names the syntax scheme")
		}
		checkCoNLLUSentence(t, sentence, syntax)
		document.Sentences = append(document.Sentences, sentence)
		sentence = CoNLLUSentence{}
	}
	for number, row := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		switch {
		case row == "":
			require.NotEmpty(t, sentence.Lines, "line %d: a blank line follows a sentence's tokens", number+1)
			flush()
		case strings.HasPrefix(row, "#"):
			require.Empty(t, sentence.Lines, "line %d: comments precede a sentence's tokens", number+1)
			sentence.Comments = append(sentence.Comments, row)
		default:
			sentence.Lines = append(sentence.Lines, parseCoNLLULine(t, number+1, row))
		}
	}
	require.Empty(t, sentence.Comments, "comments with no sentence after them")
	require.Empty(t, sentence.Lines, "the last sentence is followed by a blank line")
	return document
}

func parseCoNLLULine(t *testing.T, number int, row string) CoNLLULine {
	t.Helper()
	columns := strings.Split(row, "\t")
	require.Len(t, columns, 10, "line %d: a token line has ten columns: %q", number, row)
	for index, column := range columns {
		require.NotEmpty(t, column, "line %d column %d is empty (use _)", number, index+1)
	}
	// CoNLL-U forbids whitespace in every column but FORM, LEMMA and MISC.
	for _, index := range []int{3, 4, 5, 7, 8} {
		require.False(t, strings.ContainsFunc(columns[index], unicode.IsSpace),
			"line %d column %d %q contains whitespace", number, index+1, columns[index])
	}
	line := CoNLLULine{
		ID: columns[0], Form: columns[1], Lemma: columns[2], UPOS: domain.UPOS(columns[3]), XPOS: columns[4],
		Feats: columns[5], Head: -1, DepRel: columns[7], Deps: columns[8], Misc: map[string]string{},
	}
	switch {
	case conlluRangeID.MatchString(line.ID):
		line.Kind = CoNLLURange
	case conlluEmptyID.MatchString(line.ID):
		line.Kind = CoNLLUEmpty
	default:
		line.Kind = CoNLLUWord
	}
	if columns[6] != "_" {
		head, err := strconv.Atoi(columns[6])
		require.NoError(t, err, "line %d: HEAD is a number or _", number)
		line.Head = head
	}
	if columns[9] != "_" {
		for pair := range strings.SplitSeq(columns[9], "|") {
			key, value, ok := strings.Cut(pair, "=")
			require.True(t, ok && key != "", "line %d: MISC entry %q is key=value", number, pair)
			line.Misc[key] = value
		}
	}
	return line
}

var (
	conlluUDRelation = regexp.MustCompile(`^[a-z]+(:[a-z]+)?$`)
	conlluDepsEntry  = regexp.MustCompile(`^(\d+(?:\.[1-9]\d*)?):(.+)$`)
)

func checkCoNLLUSentence(t *testing.T, sentence CoNLLUSentence, syntax string) {
	t.Helper()
	ids := map[string]bool{"0": true}
	for _, line := range sentence.Lines {
		if line.Kind != CoNLLURange {
			ids[line.ID] = true
		}
	}
	words := 0
	rangeEnd := 0
	emptyAfter := 0
	for _, line := range sentence.Lines {
		switch line.Kind {
		case CoNLLUWord:
			words++
			require.Equal(t, strconv.Itoa(words), line.ID, "word IDs count 1..n")
			emptyAfter = 0
		case CoNLLURange:
			match := conlluRangeID.FindStringSubmatch(line.ID)
			first, _ := strconv.Atoi(match[1]) //nolint:errcheck // the pattern admits digits only
			last, _ := strconv.Atoi(match[2])  //nolint:errcheck // the pattern admits digits only
			require.Equal(t, words+1, first, "a range line precedes its first word: %s", line.ID)
			require.Greater(t, first, rangeEnd, "a range does not overlap the one before it: %s", line.ID)
			// The UD validator accepts equal endpoints (N-N), which a Multiword
			// token reduced to one emitted word writes.
			require.GreaterOrEqual(t, last, first, "a range spans at least one word: %s", line.ID)
			rangeEnd = last
		case CoNLLUEmpty:
			match := conlluEmptyID.FindStringSubmatch(line.ID)
			after, _ := strconv.Atoi(match[1]) //nolint:errcheck // the pattern admits digits only
			index, _ := strconv.Atoi(match[2]) //nolint:errcheck // the pattern admits digits only
			require.Equal(t, words, after, "an empty node follows its word: %s", line.ID)
			emptyAfter++
			require.Equal(t, emptyAfter, index, "empty nodes count 1..k: %s", line.ID)
			require.Equal(t, -1, line.Head, "empty node %s has no HEAD", line.ID)
			require.Equal(t, "_", line.DepRel, "empty node %s has no DEPREL", line.ID)
			require.NotEqual(t, "_", line.Deps, "empty node %s has DEPS", line.ID)
		}
		if line.Kind != CoNLLURange {
			checkCoNLLUDeps(t, line, ids)
		}
	}
	require.GreaterOrEqual(t, words, rangeEnd, "a range line spans words the sentence has")
	for _, line := range sentence.Lines {
		if line.Kind != CoNLLUWord {
			continue
		}
		if syntax == "absent" {
			require.Equal(t, -1, line.Head, "word %s: an absent run has no HEAD", line.ID)
			require.Equal(t, "_", line.DepRel, "word %s: an absent run has no DEPREL", line.ID)
			continue
		}
		if syntax == "ud" {
			require.Regexp(t, conlluUDRelation, line.DepRel, "word %s: a ud run's DEPREL", line.ID)
		}
		require.GreaterOrEqual(t, line.Head, 0, "word %s has a HEAD", line.ID)
		require.LessOrEqual(t, line.Head, words, "word %s: HEAD %d lies within the sentence", line.ID, line.Head)
		id, _ := strconv.Atoi(line.ID) //nolint:errcheck // checked above
		require.NotEqual(t, id, line.Head, "word %s is not its own head", line.ID)
	}
}

// depsID is a DEPS head ID as the integer pair (word, empty index): 3.1 is
// {3, 1}, follows 3 ({3, 0}) and precedes 4.
type depsID struct{ word, empty int }

func parseDepsID(id string) depsID {
	word, empty, _ := strings.Cut(id, ".")
	var parsed depsID
	parsed.word, _ = strconv.Atoi(word) //nolint:errcheck // the DEPS pattern admits digits only
	if empty != "" {
		parsed.empty, _ = strconv.Atoi(empty) //nolint:errcheck // the DEPS pattern admits digits only
	}
	return parsed
}

func (a depsID) before(b depsID) bool {
	return a.word < b.word || a.word == b.word && a.empty < b.empty
}

// checkCoNLLUDeps checks a line's DEPS: head:relation entries ascending by
// head, each head being 0 or the ID of a word or empty node of the sentence.
func checkCoNLLUDeps(t *testing.T, line CoNLLULine, ids map[string]bool) {
	t.Helper()
	if line.Deps == "_" {
		return
	}
	var previous *depsID
	for entry := range strings.SplitSeq(line.Deps, "|") {
		match := conlluDepsEntry.FindStringSubmatch(entry)
		require.NotNil(t, match, "%s: DEPS entry %q is head:relation", line.ID, entry)
		require.True(t, ids[match[1]], "%s: DEPS head %s names a node of the sentence", line.ID, match[1])
		require.NotEqual(t, line.ID, match[1], "%s is not its own DEPS head", line.ID)
		head := parseDepsID(match[1])
		require.True(t, previous == nil || previous.before(head), "%s: DEPS entries ascend by head", line.ID)
		previous = &head
	}
}
