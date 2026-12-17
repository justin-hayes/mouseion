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
// Concordance or Study page came from. It is carried beside, never inside, the
// lookup interpretation and captured priority, and it grants no authority: every
// request that consumes it revalidates owner, language, commitment, and evidence.
const (
	originKeyBook     = "from_book"
	originKeyPrefix   = "from_q"
	originKeyPage     = "from_page"
	originKeyRow      = "from_row"
	originKeyRevision = "from_rev"
	originKeyState    = "from_state"
	originKeyUpcoming = "from_upcoming"

	// maxOriginValueLength bounds every carried value so a hand-built link cannot
	// inflate each page and form that propagates it.
	maxOriginValueLength = 512
)

var originKeys = []string{originKeyBook, originKeyPrefix, originKeyPage, originKeyRow, originKeyRevision, originKeyState, originKeyUpcoming}

// browseOrigin names the Current reading Book, the applied Browse controls, the
// row the learner left from, and the live Browse evidence revision at that time.
// The revision is the freshness guard. The study language travels as the ordinary
// language parameter.
type browseOrigin struct {
	BookID   string
	Prefix   string
	Page     int
	Row      string
	Revision string
	// State is the applied Study state filter, empty for every state.
	State string
	// Upcoming is the applied Coming up filter.
	Upcoming bool
}

// Active reports whether this origin names a Book. A direct
// Concordance visit has none, and none is ever fabricated.
func (o browseOrigin) Active() bool { return o.BookID != "" }

// hasOriginKeys reports whether a request carries any origin parameter.
func hasOriginKeys(values url.Values) bool {
	return slices.ContainsFunc(originKeys, values.Has)
}

// parseBrowseOrigin reads a syntactically valid origin. Any malformed or
// partial origin is dropped whole rather than repaired or partly honored.
func parseBrowseOrigin(values url.Values) browseOrigin {
	for _, key := range originKeys {
		if len(values.Get(key)) > maxOriginValueLength {
			return browseOrigin{}
		}
	}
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

// Values returns the origin parameters, or none for an inactive origin.
func (o browseOrigin) Values() url.Values {
	values := url.Values{}
	if !o.Active() {
		return values
	}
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

// ReturnURL is Back to book vocabulary: the Book's detail page at the prefix,
// Study state filter, page, evidence revision and row the learner left from.
// The page revalidates the evidence revision before showing anything.
func (o browseOrigin) ReturnURL() string {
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
