package classical

import (
	"errors"
	"regexp"
	"strings"
)

// Credit is the upstream metadata a layer declares for crediting the text it
// supplies. It is the structured data the classical EPUB's imprint is filled
// from, so no credit value is hard-coded in the generator.
type Credit struct {
	// ReleaseName is the release's full name, such as "Opera Graeca Adnotata".
	ReleaseName string `json:"releaseName"`
	// Abbreviation is the release's short name, such as "OGA".
	Abbreviation string `json:"abbreviation"`
	// RepositoryURL is the upstream repository the release is published from.
	RepositoryURL string `json:"repositoryURL"`
	// Licence is the licence's name, such as "Creative Commons
	// Attribution-ShareAlike 4.0 International".
	Licence string `json:"licence"`
	// LicenceURL is the licence deed's URL.
	LicenceURL string `json:"licenceURL"`
}

// TextCredit is a text layer's credit with the release version and DOI its
// layer record names. It is everything an imprint says about the text's chain
// of custody.
type TextCredit struct {
	ReleaseName   string
	Abbreviation  string
	Release       string
	DOI           string
	RepositoryURL string
	Licence       string
	LicenceURL    string
}

// Validate reports whether a credit carries every value an imprint shows.
func (c Credit) Validate() error {
	switch {
	case strings.TrimSpace(c.ReleaseName) == "":
		return errors.New("release name is required")
	case strings.TrimSpace(c.Abbreviation) == "":
		return errors.New("release abbreviation is required")
	case !isAbsoluteHTTPURL(c.RepositoryURL):
		return errors.New("repository URL must be an absolute HTTP URL")
	case strings.TrimSpace(c.Licence) == "":
		return errors.New("licence name is required")
	case !isAbsoluteHTTPURL(c.LicenceURL):
		return errors.New("licence URL must be an absolute HTTP URL")
	}
	return nil
}

// Complete reports whether a text credit carries every value an imprint shows.
func (c TextCredit) Complete() bool {
	return strings.TrimSpace(c.ReleaseName) != "" &&
		strings.TrimSpace(c.Abbreviation) != "" &&
		strings.TrimSpace(c.Release) != "" &&
		isDOI(c.DOI) &&
		isAbsoluteHTTPURL(c.RepositoryURL) &&
		strings.TrimSpace(c.Licence) != "" &&
		isAbsoluteHTTPURL(c.LicenceURL)
}

// DOILink is the https://doi.org URL of the credit's DOI.
func (c TextCredit) DOILink() string { return "https://doi.org/" + c.DOI }

// TextCredit returns the imprint credit a layer declares. The layer must carry
// a complete credit and the record DOI its release is published under.
func (l Layer) TextCredit() (TextCredit, bool) {
	if l.Credit == nil {
		return TextCredit{}, false
	}
	credit := TextCredit{
		ReleaseName:   l.Credit.ReleaseName,
		Abbreviation:  l.Credit.Abbreviation,
		Release:       strings.TrimSpace(l.Release),
		DOI:           strings.TrimSpace(l.Record),
		RepositoryURL: l.Credit.RepositoryURL,
		Licence:       l.Credit.Licence,
		LicenceURL:    l.Credit.LicenceURL,
	}
	if !credit.Complete() {
		return TextCredit{}, false
	}
	return credit, true
}

// TextCredit returns the imprint credit of one layer by key.
func (l Layers) TextCredit(key string) (TextCredit, bool) {
	layer, ok := l.Layer(key)
	if !ok {
		return TextCredit{}, false
	}
	return layer.TextCredit()
}

// doiPattern matches a DOI in its bare 10.<registrant>/<suffix> form.
var doiPattern = regexp.MustCompile(`^10\.[0-9]{4,9}/[^[:space:]]+$`)

// isDOI reports whether value is a bare DOI such as 10.5281/zenodo.15199546.
func isDOI(value string) bool { return doiPattern.MatchString(strings.TrimSpace(value)) }
