package readingfeed

import (
	"encoding/xml"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// The OPDS link relations the Reading feed's entries carry.
const (
	acquisitionRel    = "http://opds-spec.org/acquisition"
	coverImageRel     = "http://opds-spec.org/image"
	coverThumbnailRel = "http://opds-spec.org/image/thumbnail"
)

const (
	epubType        = "application/epub+zip"
	acquisitionType = "application/atom+xml;profile=opds-catalog;kind=acquisition"
)

type feed struct {
	XMLName xml.Name `xml:"feed"`
	Xmlns   string   `xml:"xmlns,attr"`
	XmlnsDC string   `xml:"xmlns:dc,attr"`
	ID      string   `xml:"id"`
	Title   string   `xml:"title"`
	Updated string   `xml:"updated"`
	Links   []link   `xml:"link"`
	Entries []entry  `xml:"entry"`
}

type entry struct {
	ID       string  `xml:"id"`
	Title    string  `xml:"title"`
	Updated  string  `xml:"updated"`
	Author   *author `xml:"author"`
	Language string  `xml:"dc:language,omitempty"`
	Content  *text   `xml:"content"`
	Links    []link  `xml:"link"`
}

type author struct {
	Name string `xml:"name"`
}

type text struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type link struct {
	Rel    string `xml:"rel,attr"`
	Href   string `xml:"href,attr"`
	Type   string `xml:"type,attr,omitempty"`
	Length string `xml:"length,attr,omitempty"`
}

func newFeed(id, title string, updated time.Time, selfHref string) feed {
	return feed{
		Xmlns: "http://www.w3.org/2005/Atom", XmlnsDC: "http://purl.org/dc/terms/",
		ID: id, Title: title, Updated: formatTime(updated),
		Links: []link{
			{Rel: "self", Href: selfHref, Type: acquisitionType},
			{Rel: "start", Href: rootPath, Type: acquisitionType},
		},
	}
}

func bookEntry(b domain.ReadingFeedBook) entry {
	e := entry{
		ID: "urn:uuid:" + b.ID, Title: b.Title, Updated: formatTime(b.UpdatedAt), Language: b.Language,
		Links: []link{{Rel: acquisitionRel, Href: fileHref(b.ID), Type: epubType, Length: strconv.FormatInt(b.Size, 10)}},
	}
	if b.Status != "" {
		e.Content = &text{Type: "text", Value: b.Status}
	}
	if b.HasCover {
		e.Links = append(e.Links,
			link{Rel: coverImageRel, Href: coverHref(b.ID)},
			link{Rel: coverThumbnailRel, Href: coverHref(b.ID)})
	}
	if b.Author != "" {
		e.Author = &author{Name: b.Author}
	}
	return e
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func writeFeed(w http.ResponseWriter, contentType string, f feed) {
	body, err := xml.Marshal(f)
	if err != nil {
		log.Printf("opds: marshal feed: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(append([]byte(xml.Header), body...)); err != nil { //nolint:gosec // body is encoding/xml output, which escapes every value
		log.Printf("opds: write feed: %v", err)
	}
}
