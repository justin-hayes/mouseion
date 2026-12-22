package webapp

import (
	"encoding/hex"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// Browse origin query keys. An origin is the Reading Browse excursion a
// Concordance or Study page came from, either a Book's word list or the Corpus
// Vocabulary view. It is carried beside, never inside, the lookup
// interpretation and captured priority, and it grants no authority: every
// request that consumes it revalidates owner, language, commitment, and
// evidence.
const (
	originKeyBook       = "from_book"
	originKeyVocabulary = "from_vocabulary"
	originKeyBooks      = "from_books"
	originKeyPrefix     = "from_q"
	originKeyPOS        = "from_pos"
	originKeySort       = "from_sort"
	originKeyPage       = "from_page"
	originKeyRow        = "from_row"
	originKeyRevision   = "from_rev"
	originKeyState      = "from_state"
	originKeyUpcoming   = "from_upcoming"

	// maxOriginValueLength bounds every carried value so a hand-built link cannot
	// inflate each page and form that propagates it.
	maxOriginValueLength = 512
	// maxOriginBooks bounds the repeatable Vocabulary Book selection an origin
	// may carry.
	maxOriginBooks = 200
)

var originKeys = []string{
	originKeyBook, originKeyVocabulary, originKeyBooks, originKeyPrefix, originKeyPOS,
	originKeySort, originKeyPage, originKeyRow, originKeyRevision, originKeyState, originKeyUpcoming,
}

var vocabularyOnlyOriginKeys = []string{originKeyBooks, originKeyPOS, originKeySort}

// browseOrigin names the Current reading Book or the Vocabulary list, the
// applied Browse controls, the row the learner left from, and the live Browse
// evidence revision at that time. The revision is the freshness guard. The study
// language travels in the page's address and is supplied for return links.
type browseOrigin struct {
	BookID string
	// Vocabulary marks a Vocabulary origin; BookID is then empty and Books is
	// the selected Book ids.
	Vocabulary bool
	Language   string
	Books      []string
	POS        []string
	Sort       string
	Prefix     string
	Page       int
	Row        string
	Revision   string
	// State is the applied Study state filter, empty for every state.
	State string
	// Upcoming is the applied Coming up filter.
	Upcoming bool
}

// Active reports whether this origin names a Book or the Vocabulary list. A
// direct Concordance visit has none, and none is ever fabricated.
func (o browseOrigin) Active() bool { return o.BookID != "" || o.Vocabulary }

// hasOriginKeys reports whether a request carries any origin parameter.
func hasOriginKeys(values url.Values) bool {
	return slices.ContainsFunc(originKeys, values.Has)
}

// rawQueryHasOriginKey reports whether a raw query string names any origin
// key, even when its value has malformed encoding that ParseQuery drops.
func rawQueryHasOriginKey(rawQuery string) bool {
	for part := range strings.SplitSeq(rawQuery, "&") {
		if part == "" {
			continue
		}
		rawKey, _, _ := strings.Cut(part, "=")
		key, err := url.QueryUnescape(rawKey)
		if err != nil {
			key = rawKey
		}
		if slices.Contains(originKeys, key) {
			return true
		}
	}
	return false
}

// parseBrowseOrigin reads a syntactically valid origin. Any malformed or
// partial origin is dropped whole rather than repaired or partly honored.
func parseBrowseOrigin(values url.Values) browseOrigin {
	if !originValuesWithinLength(values) {
		return browseOrigin{}
	}
	if _, present := values[originKeyVocabulary]; present {
		return parseVocabularyBrowseOrigin(values)
	}
	if slices.ContainsFunc(vocabularyOnlyOriginKeys, values.Has) {
		return browseOrigin{}
	}
	return parseBookBrowseOrigin(values)
}

// originValuesWithinLength reports whether every carried origin value fits the
// per-value bound, including every repeated Book and part-of-speech value.
func originValuesWithinLength(values url.Values) bool {
	for _, key := range originKeys {
		for _, value := range values[key] {
			if len(value) > maxOriginValueLength {
				return false
			}
		}
	}
	return true
}

// parseBookBrowseOrigin reads the Book word-list form of an origin.
func parseBookBrowseOrigin(values url.Values) browseOrigin {
	origin := browseOrigin{
		BookID: strings.TrimSpace(values.Get(originKeyBook)),
		Prefix: values.Get(originKeyPrefix), Row: values.Get(originKeyRow), Revision: values.Get(originKeyRevision), Page: 1,
		State: values.Get(originKeyState),
	}
	if _, ok := bookWordStateFilterOf(origin.State); !ok {
		return browseOrigin{}
	}
	upcomingValues, upcomingPresent := values[originKeyUpcoming]
	if upcomingPresent {
		if len(upcomingValues) != 1 || upcomingValues[0] != "1" {
			return browseOrigin{}
		}
		origin.Upcoming = true
	}
	if raw := values.Get(originKeyPage); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 {
			return browseOrigin{}
		}
		origin.Page = page
	}
	if !origin.Active() {
		return browseOrigin{}
	}
	return origin
}

// singleOriginValue reads a single-valued origin field and reports whether it
// is present and whether it is well formed (not repeated, including an empty
// value list).
func singleOriginValue(values url.Values, key string) (value string, present, valid bool) {
	raw, present := values[key]
	if !present {
		return "", false, true
	}
	if len(raw) != 1 {
		return "", true, false
	}
	return raw[0], true, true
}

// parseVocabularyBrowseOrigin reads the Vocabulary form of an origin, marked by
// from_vocabulary=1. It validates syntax only: Book ownership and language are
// validated by the Vocabulary view when the learner returns.
func parseVocabularyBrowseOrigin(values url.Values) browseOrigin {
	marker, present, valid := singleOriginValue(values, originKeyVocabulary)
	if !valid || !present || marker != "1" {
		return browseOrigin{}
	}
	// A Vocabulary origin cannot also name a Book's word list.
	if _, both := values[originKeyBook]; both {
		return browseOrigin{}
	}
	books, ok := parseVocabularyOriginBooks(values)
	if !ok {
		return browseOrigin{}
	}
	origin := browseOrigin{Vocabulary: true, Books: books, Page: 1}
	if !parseVocabularyOriginText(values, &origin) {
		return browseOrigin{}
	}
	if !parseVocabularyOriginOrder(values, &origin) {
		return browseOrigin{}
	}
	if !parseVocabularyOriginPosition(values, &origin) {
		return browseOrigin{}
	}
	return origin
}

func parseVocabularyOriginBooks(values url.Values) ([]string, bool) {
	raw, present := values[originKeyBooks]
	if !present {
		return nil, true
	}
	if len(raw) == 0 || len(raw) > maxOriginBooks || slices.Contains(raw, "") {
		return nil, false
	}
	return vocabularyCanonicalBooks(raw), true
}

func parseVocabularyOriginText(values url.Values, origin *browseOrigin) bool {
	prefix, _, valid := singleOriginValue(values, originKeyPrefix)
	if !valid {
		return false
	}
	stateRaw, statePresent, valid := singleOriginValue(values, originKeyState)
	if !valid {
		return false
	}
	origin.Prefix = prefix
	if statePresent {
		state, ok := bookWordStateFilterOf(stateRaw)
		if !ok {
			return false
		}
		origin.State = string(state)
	}
	return true
}

func parseVocabularyOriginOrder(values url.Values, origin *browseOrigin) bool {
	pos, ok := parseVocabularyOriginPOS(values)
	if !ok {
		return false
	}
	origin.POS = pos
	sortRaw, sortPresent, valid := singleOriginValue(values, originKeySort)
	if !valid {
		return false
	}
	if sortPresent {
		switch sortRaw {
		case vocabularySortOccurrences:
		case vocabularySortBooks, vocabularySortLemma:
			origin.Sort = sortRaw
		default:
			return false
		}
	}
	upcomingRaw, upcomingPresent, valid := singleOriginValue(values, originKeyUpcoming)
	if !valid {
		return false
	}
	if upcomingPresent {
		if upcomingRaw != "1" {
			return false
		}
		origin.Upcoming = true
	}
	return true
}

func parseVocabularyOriginPOS(values url.Values) ([]string, bool) {
	raw, present := values[originKeyPOS]
	if !present {
		return nil, true
	}
	if len(raw) == 0 {
		return nil, false
	}
	for _, value := range raw {
		if !vocabularyUPOSAllowed(value) {
			return nil, false
		}
	}
	return canonicalVocabularyUPOS(raw), true
}

func parseVocabularyOriginPosition(values url.Values, origin *browseOrigin) bool {
	pageRaw, pagePresent, valid := singleOriginValue(values, originKeyPage)
	if !valid {
		return false
	}
	if pagePresent {
		if pageRaw == "" {
			return false
		}
		page, ok := parseVocabularyPage(pageRaw)
		if !ok {
			return false
		}
		origin.Page = page
	}
	row, rowPresent, valid := singleOriginValue(values, originKeyRow)
	if !valid || (rowPresent && row == "") {
		return false
	}
	revision, revisionPresent, valid := singleOriginValue(values, originKeyRevision)
	if !valid || (revisionPresent && revision == "") {
		return false
	}
	origin.Row, origin.Revision = row, revision
	return true
}

// Values returns the origin parameters, or none for an inactive origin.
func (o browseOrigin) Values() url.Values {
	if !o.Active() {
		return url.Values{}
	}
	if o.Vocabulary {
		return o.vocabularyValues()
	}
	return o.bookValues()
}

func (o browseOrigin) vocabularyValues() url.Values {
	values := url.Values{}
	values.Set(originKeyVocabulary, "1")
	for _, book := range vocabularyCanonicalBooks(o.Books) {
		if book != "" {
			values.Add(originKeyBooks, book)
		}
	}
	if o.Prefix != "" {
		values.Set(originKeyPrefix, o.Prefix)
	}
	if o.State != "" {
		values.Set(originKeyState, o.State)
	}
	for _, upos := range canonicalVocabularyUPOS(o.POS) {
		values.Add(originKeyPOS, upos)
	}
	if !o.Upcoming && o.Sort != "" && o.Sort != vocabularySortOccurrences {
		values.Set(originKeySort, o.Sort)
	}
	if o.Upcoming {
		values.Set(originKeyUpcoming, "1")
	}
	if o.Page > 1 {
		values.Set(originKeyPage, strconv.Itoa(o.Page))
	}
	if o.Row != "" {
		values.Set(originKeyRow, o.Row)
	}
	if o.Revision != "" {
		values.Set(originKeyRevision, o.Revision)
	}
	return values
}

func (o browseOrigin) bookValues() url.Values {
	values := url.Values{}
	values.Set(originKeyBook, o.BookID)
	if o.Prefix != "" {
		values.Set(originKeyPrefix, o.Prefix)
	}
	if o.Page > 1 {
		values.Set(originKeyPage, strconv.Itoa(o.Page))
	}
	if o.Row != "" {
		values.Set(originKeyRow, o.Row)
	}
	if o.Revision != "" {
		values.Set(originKeyRevision, o.Revision)
	}
	if o.State != "" {
		values.Set(originKeyState, o.State)
	}
	if o.Upcoming {
		values.Set(originKeyUpcoming, "1")
	}
	return values
}

// Apply appends the origin to a local URL, keeping any fragment. An inactive
// origin leaves the URL unchanged.
func (o browseOrigin) Apply(raw string) string {
	if !o.Active() {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	query := parsed.Query()
	maps.Copy(query, o.Values())
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// ReturnURL is Back to book vocabulary or Back to Vocabulary: the list page at
// the Books, filters, sort, page, evidence revision and row the learner left
// from. The page revalidates the evidence revision before showing anything.
func (o browseOrigin) ReturnURL() string {
	if o.Vocabulary {
		return vocabularyURL(o.Language, vocabularyAddress{
			Books: o.Books, Page: max(o.Page, 1), Revision: o.Revision, Row: o.Row,
			Prefix: o.Prefix, State: o.State, POS: o.POS, Sort: o.Sort, Upcoming: o.Upcoming,
		})
	}
	return bookWordsURL(o.BookID, bookWordsFilter{Prefix: o.Prefix, State: o.State, Upcoming: o.Upcoming}, max(o.Page, 1), o.Revision, o.Row, nil)
}

// browseRowKey identifies a Browse row by its effective identity. The lexical
// discriminator is appended only when present, so modern-language rows keep the
// key and the links they already have.
func browseRowKey(upos domain.UPOS, lemma, discriminator string) string {
	key := string(upos) + ":" + lemma
	if discriminator != "" {
		key += ":" + discriminator
	}
	return key
}

// browseRowElementID is the stable anchor of a Browse row.
func browseRowElementID(key string) string {
	return "browse-row-" + hex.EncodeToString([]byte(key))
}
