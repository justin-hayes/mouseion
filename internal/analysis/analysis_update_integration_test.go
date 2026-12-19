//go:build integration

package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pipelineFixture is a running analysis service whose normalization version
// the test moves, as an NLP deployment would.
type pipelineFixture struct {
	mu            sync.Mutex
	reported      string
	profile       string // the normalization profile; empty means "casefold"
	produced      string
	unreadable    bool
	notReady      bool
	multiword     bool // Guten is expanded to Gu + ten under one Multiword token
	entities      bool // Tag is inside a person entity
	italian       bool // an Italian request gets ce l'ho fatta a superare l'esame
	rewritten     bool // the Italian analysis gives fatta its farcela Full lemma
	french        bool // a French request gets Cet évènement a changé.
	greek         bool // a Greek request gets είδα τον πατέρα
	greekFixed    bool // the later Greek analysis repairs the tested Greek headword
	greekEnclitic bool // a Greek request gets το αυτοκίνητό μου
	greekDoublet  bool // a Greek request gets Μιλώ πολύ., canonicalised by its version
	// greekException requests the one-token Greek sentence ήπιε, and
	// greekExceptionFixed gives it the reviewed πίνω headword.
	greekException      bool
	greekExceptionFixed bool
	// greekMediopassive requests Χάθηκα στα στενά, and greekMediopassiveFixed
	// moves Χάθηκα from its active χάνω to the opaque Full lemma χάνομαι.
	greekMediopassive      bool
	greekMediopassiveFixed bool
	// greekParticiple requests the one-token Greek sentence κουρασμένος, and
	// greekParticipleFixed gives it the lexicalised participle headword.
	greekParticiple      bool
	greekParticipleFixed bool
	gate                 chan error
	// languages overrides the advertised languages; nil advertises German only.
	languages []string
	// identities overrides the reported and produced normalization identity per
	// language, so one test can hold several languages at once.
	identities map[string]analyzer.NormalizationProfile
}

// identity returns the reported and produced normalization identity for a
// language. The caller holds the mutex.
func (p *pipelineFixture) identity(language string) analyzer.NormalizationProfile {
	if identity, ok := p.identities[language]; ok {
		return identity
	}
	return analyzer.NormalizationProfile{Name: p.profileName(), Version: p.produced}
}

func (p *pipelineFixture) set(reported, produced string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reported, p.produced = reported, produced
}

func (p *pipelineFixture) profileName() string {
	if p.profile == "" {
		return "casefold"
	}
	return p.profile
}

func (p *pipelineFixture) GetCapabilities(context.Context) (analyzer.Capabilities, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unreadable {
		return analyzer.Capabilities{}, errors.New("NLP unreachable")
	}
	languages := p.languages
	if len(languages) == 0 {
		languages = []string{"de"}
	}
	capabilities := make([]analyzer.LanguageCapability, 0, len(languages))
	for _, language := range languages {
		identity := p.identity(language)
		capabilities = append(capabilities, analyzer.LanguageCapability{
			Language: language, SupportedFeatures: []string{"tokenize", "pos", "lemma", "depparse"}, Ready: !p.notReady,
			NormalizationProfile: identity.Name, NormalizationVersion: identity.Version,
		})
	}
	return analyzer.Capabilities{Languages: capabilities}, nil
}

func (p *pipelineFixture) analyze(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
	p.mu.Lock()
	gate := p.gate
	identity := p.identity(req.Language)
	produced, profile := identity.Version, identity.Name
	multiword, entities := p.multiword, p.entities
	italian, rewritten := p.italian, p.rewritten
	french := p.french
	greek, greekFixed, greekEnclitic := p.greek, p.greekFixed, p.greekEnclitic
	greekDoublet := p.greekDoublet
	greekException, greekExceptionFixed := p.greekException, p.greekExceptionFixed
	mediopassive, mediopassiveFixed := p.greekMediopassive, p.greekMediopassiveFixed
	greekParticiple, greekParticipleFixed := p.greekParticiple, p.greekParticipleFixed
	p.mu.Unlock()
	if gate != nil {
		if err := <-gate; err != nil {
			return analyzer.Result{}, err
		}
	}
	length := uint64(len([]rune(req.Document.Text)))
	// parsed builds one token of a fixture sentence with its parse.
	parsed := func(surface, rawLemma, canonical, upos, dependency string, start, end uint64, head uint32) analyzer.Token {
		return analyzer.Token{
			Surface: surface, RawLemma: rawLemma, CanonicalLemma: canonical, UPOS: domain.UPOS(upos),
			Dependency: dependency, Head: head, Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: start, EndOffset: end},
		}
	}
	if req.Language == "el" && greekEnclitic {
		car := "αυτοκίνητό"
		if greekFixed {
			car = "αυτοκίνητο"
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{
					parsed("το", "ο", "ο", "DET", "det", 0, 2, 1),
					parsed("αυτοκίνητό", "αυτοκίνητό", car, "NOUN", "root", 3, 13, 1),
					parsed("μου", "μου", "μου", "PRON", "nmod", 14, 17, 1),
				},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "el" && greekDoublet {
		// The deployment's canonicalization follows the version it reports, so
		// the same text analysed under version 12 keeps *μιλώ* while version 13
		// folds it to the dictionary's main headword *μιλάω* (ADR 0188 §3).
		greekProfile, err := canonicalization.Lookup("el", produced)
		if err != nil {
			return analyzer.Result{}, err
		}
		token := func(surface, upos, dependency string, start, end uint64, head uint32) analyzer.Token {
			return analyzer.Token{
				Surface: surface, RawLemma: strings.ToLower(surface), CanonicalLemma: greekProfile.Canonical(surface),
				UPOS: domain.UPOS(upos), Dependency: dependency, Head: head,
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: start, EndOffset: end},
			}
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{
					token("Μιλώ", "VERB", "root", 0, 4, 0),
					token("πολύ", "ADV", "advmod", 5, 9, 0),
					token(".", "PUNCT", "punct", 9, 10, 0),
				},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "el" && greek {
		eida := "έδω"
		if greekFixed {
			eida = "βλέπω"
		}
		patéra := "πατέρα"
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{
					parsed("είδα", "έδω", eida, "VERB", "root", 0, 4, 0),
					parsed("τον", "ο", "ο", "DET", "det", 5, 8, 2),
					parsed("πατέρα", "πατέρα", patéra, "NOUN", "obj", 9, 15, 0),
				},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "el" && greekException {
		ipie := "θέτω"
		if greekExceptionFixed {
			ipie = "πίνω"
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{{
					Surface: "ήπιε", RawLemma: "θέτω", CanonicalLemma: ipie, UPOS: domain.UPOS("VERB"),
					Dependency: "root", Head: 0,
					Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: 0, EndOffset: 4},
				}},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "el" && mediopassive {
		chathika := "χάνω"
		if mediopassiveFixed {
			chathika = "χάνομαι"
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{
					parsed("Χάθηκα", "χάνω", chathika, "VERB", "root", 0, 6, 0),
					parsed("στα", "σε", "σε", "ADP", "case", 7, 10, 2),
					parsed("στενά", "στενός", "στενόσ", "ADJ", "obl", 11, 16, 0),
				},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "el" && greekParticiple {
		kourasmenos := "κουράζω"
		if greekParticipleFixed {
			kourasmenos = "κουρασμένοσ"
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{{
					Surface: "κουρασμένος", RawLemma: "κουράζω", CanonicalLemma: kourasmenos, UPOS: domain.UPOS("VERB"),
					Dependency: "root", Head: 0,
					Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: 0, EndOffset: 11},
				}},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "it" && italian {
		fatta := "fare"
		if rewritten {
			fatta = "farcela"
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{
					parsed("ce", "ce", "ce", "PRON", "expl", 0, 2, 3),
					parsed("l'", "lo", "lo", "PRON", "obj", 3, 5, 3),
					parsed("ho", "avere", "avere", "AUX", "aux", 5, 7, 3),
					parsed("fatta", "fare", fatta, "VERB", "root", 8, 13, 3),
					parsed("a", "a", "a", "ADP", "mark", 14, 15, 5),
					parsed("superare", "superare", "superare", "VERB", "xcomp", 16, 24, 3),
					parsed("l'", "il", "il", "DET", "det", 25, 27, 7),
					parsed("esame", "esame", "esame", "NOUN", "obj", 27, 32, 5),
				},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	if req.Language == "fr" && french {
		frenchProfile, err := canonicalization.Lookup("fr", produced)
		if err != nil {
			return analyzer.Result{}, err
		}
		token := func(surface, rawLemma, upos, dependency string, start, end uint64) analyzer.Token {
			return analyzer.Token{
				Surface: surface, RawLemma: rawLemma, CanonicalLemma: frenchProfile.Canonical(rawLemma),
				UPOS: domain.UPOS(upos), Dependency: dependency, Head: 3,
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: start, EndOffset: end},
			}
		}
		return analyzer.Result{
			SchemaVersion: "1.0.0", Language: req.Language,
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
			NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
			Sentences: []analyzer.Sentence{{
				Text: req.Document.Text,
				Tokens: []analyzer.Token{
					token("Cet", "ce", "DET", "det", 0, 3),
					token("évènement", "évènement", "NOUN", "nsubj", 4, 13),
					token("a", "avoir", "AUX", "aux:tense", 14, 15),
					token("changé", "changer", "VERB", "root", 16, 22),
					token(".", ".", "PUNCT", "punct", 23, 24),
				},
				Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length},
			}},
		}, nil
	}
	// The last token's source lemma follows the produced normalization version,
	// so a later version changes that one token's identity and no other.
	changing := "Ende"
	if produced != "1" {
		changing = "Ende-" + produced
	}
	token := func(surface, rawLemma, canonical string, start, end uint64) analyzer.Token {
		dependency := "dep" // every token depends on the first, which is the root
		if start == 0 {
			dependency = "root"
		}
		return analyzer.Token{
			Surface: surface, RawLemma: rawLemma, CanonicalLemma: canonical, UPOS: "NOUN", Dependency: dependency,
			Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: start, EndOffset: end},
		}
	}
	tokens := []analyzer.Token{token("Tag", "Tag", "tag", 0, 3), token("Guten", "Guten", "guten", 4, 9), token("Wort", "Wort", "wort", 10, 14), token("Ende", changing, "ende", 15, 19)}
	sentence := analyzer.Sentence{Text: req.Document.Text, Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, EndOffset: length}}
	if multiword {
		// The two words of the Multiword token share its span, as Stanza reports them.
		tokens = []analyzer.Token{tokens[0], token("Gu", "Gu", "gu", 4, 9), token("ten", "ten", "ten", 4, 9), tokens[2], tokens[3]}
		sentence.MultiwordTokens = []analyzer.MultiwordToken{{FirstWord: 1, LastWord: 2, WrittenForm: "Guten", Location: analyzer.SourceLocation{SourceDocumentID: req.Document.ID, StartOffset: 4, EndOffset: 9}}}
	}
	sentence.Tokens = tokens
	if entities {
		sentence.Entities = []analyzer.NamedEntity{{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson}}
	}
	schema := "1.0.0"
	if multiword {
		schema = "1.2.0"
	}
	return analyzer.Result{
		SchemaVersion: schema, Language: req.Language,
		Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fake", AnalyzerVersion: "1"},
		NormalizationProfile: analyzer.NormalizationProfile{Name: profile, Version: produced},
		Sentences:            []analyzer.Sentence{sentence},
	}, nil
}

type analysisUpdateHarness struct {
	store    *persistence.PostgresStore
	service  *Service
	pipeline *pipelineFixture
	owner    string
}

func newAnalysisUpdateHarness(t *testing.T, ctx context.Context, name string) analysisUpdateHarness {
	t.Helper()
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis store", store.Close)
	owner, err := store.CreateUser(ctx, name)
	require.NoError(t, err)
	pipeline := &pipelineFixture{reported: "1", produced: "1"}
	client, err := NewClient(pool, persistence.NewStore(pool), &analyzertest.Fake{AnalyzeFunc: pipeline.analyze}, pipeline, time.Now)
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "analysis client", client.Stop)
	return analysisUpdateHarness{store: store, service: NewService(pool, client).WithStore(store).WithCapabilities(pipeline), pipeline: pipeline, owner: owner.ID}
}

// analyzedToReadBook analyses a To Read Book through the worker under the
// pipeline's current identity and returns its published run.
func (h analysisUpdateHarness) analyzedToReadBook(t *testing.T, ctx context.Context, slug string) (domain.Book, domain.SourceMaterial, domain.AnalysisJobHandle) {
	t.Helper()
	return h.analyzedToReadBookIn(t, ctx, slug, "de")
}

// analyzedToReadBookIn analyses a To Read Book in language through the worker
// under the pipeline's current identity.
func (h analysisUpdateHarness) analyzedToReadBookIn(t *testing.T, ctx context.Context, slug, language string) (domain.Book, domain.SourceMaterial, domain.AnalysisJobHandle) {
	t.Helper()
	return h.analyzedToReadBookTextIn(t, ctx, slug, language, "Tag Guten Wort Ende")
}

// analyzedToReadBookTextIn analyses a To Read Book in language over the given
// source text under the pipeline's current identity.
func (h analysisUpdateHarness) analyzedToReadBookTextIn(t *testing.T, ctx context.Context, slug, language, text string) (domain.Book, domain.SourceMaterial, domain.AnalysisJobHandle) {
	t.Helper()
	book, err := h.store.CreateBook(ctx, domain.Book{OwnerID: h.owner, Title: "Update " + slug, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language})
	require.NoError(t, err)
	source, err := putAnalysisUpdateSource(ctx, h.store, h.owner, "update-"+slug, book.Title, text, "sha256:update-"+slug, language)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner, book.ID, source.ID))
	handle, err := h.service.SubmitReadingBookAnalysis(ctx, h.owner, book.ID, source.ID)
	require.NoError(t, err)
	status, err := h.service.Wait(ctx, h.owner, handle.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State, status.Error)
	require.Equal(t, handle.RunID, h.publishedRun(t, ctx, book.ID))
	return book, source, handle
}

// putAnalysisUpdateSource stores an EPUB source in the requested language. The
// shared helper hardcodes German, and this test needs one source per language.
func putAnalysisUpdateSource(ctx context.Context, store *persistence.PostgresStore, owner, identifier, title, text, hash, language string) (domain.SourceMaterial, error) {
	return store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: owner, Language: language, SourceIdentifier: identifier, Title: title,
		MediaType: "application/epub+zip", ContentHash: hash, Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, identifier), Order: 0, SpineIndex: 0, ManifestID: identifier,
		SourceHref: identifier, ResolvedHref: identifier, Text: text,
		EndOffset: uint64(len([]rune(text))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
}

func (h analysisUpdateHarness) publishedRun(t *testing.T, ctx context.Context, bookID string) string {
	t.Helper()
	var runID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, h.owner, bookID).Scan(&runID))
	return runID
}

func (h analysisUpdateHarness) runCount(t *testing.T, ctx context.Context, sourceID string) int {
	t.Helper()
	var count int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1 AND source_material_id=$2`, h.owner, sourceID).Scan(&count))
	return count
}

func (h analysisUpdateHarness) classification(t *testing.T, ctx context.Context, bookID string) domain.BookEvidenceClassification {
	t.Helper()
	books, err := h.store.ListMyBooksWithEvidence(ctx, h.owner)
	require.NoError(t, err)
	for _, book := range books {
		if book.Book.ID == bookID {
			return book.Classification()
		}
	}
	t.Fatalf("Book %s not listed", bookID)
	return domain.BookEvidenceClassification{}
}

func TestAnalysisUpdateReplacesOutdatedAnalysisThroughOneConfirmedRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update")
	book, source, original := h.analyzedToReadBook(t, ctx, "replace")
	currentKey := domain.AnalysisUpdateTarget{AnalyzerName: snapshotAnalyzerName, AnalyzerVersion: snapshotAnalyzerVersion, NormalizationProfile: "casefold", NormalizationVersion: "1"}.Key()

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, offers, "a current analysis is not offered an update")
	noop, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, original.RunID, currentKey)
	require.NoError(t, err)
	assert.Equal(t, original.RunID, noop.RunID, "submitting under the current identity returns the existing run")
	again, err := h.service.SubmitReadingBookAnalysis(ctx, h.owner, book.ID, source.ID)
	require.NoError(t, err)
	assert.Equal(t, original.RunID, again.RunID)
	assert.Equal(t, 1, h.runCount(t, ctx, source.ID))

	var corpusID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	var documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	// Four decisions on the published analysis: a correction that carries, one
	// the new token already has (absorbed), an exclusion that carries, and a
	// correction on the token whose source lemma the update changes.
	_, err = h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,0,3,'tagen','casefold','1',false),
		      ($1,$2,$3,$4,$5,4,9,'guten','casefold','1',false),
		      ($1,$2,$3,$4,$5,10,14,NULL,NULL,NULL,true),
		      ($1,$2,$3,$4,$5,15,19,'enden','casefold','1',false)`, h.owner, book.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	h.pipeline.set("2", "2")
	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID, "not-a-uuid"})
	require.NoError(t, err)
	require.Contains(t, offers, source.ID)
	offer := offers[source.ID]
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, 3, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)
	assert.Equal(t, "2", offer.Target.NormalizationVersion)

	// The service moved on again before the learner confirmed.
	h.pipeline.set("3", "3")
	_, err = h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, offer.PublishedRunID, offer.Target.Key())
	require.ErrorIs(t, err, domain.ErrAnalysisUpdateChanged)
	h.pipeline.set("2", "2")
	_, err = h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, "00000000-0000-0000-0000-000000000000", offer.Target.Key())
	require.ErrorIs(t, err, domain.ErrAnalysisUpdateChanged, "a changed published analysis is revalidated too")
	assert.Equal(t, 1, h.runCount(t, ctx, source.ID), "a changed offer submits nothing")

	gate := make(chan error)
	h.pipeline.mu.Lock()
	h.pipeline.gate = gate
	h.pipeline.mu.Unlock()
	var wg sync.WaitGroup
	handles := make([]domain.AnalysisJobHandle, 2)
	errs := make([]error, 2)
	for i := range handles {
		wg.Go(func() {
			handles[i], errs[i] = h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, offer.PublishedRunID, offer.Target.Key())
		})
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.Equal(t, handles[0].RunID, handles[1].RunID, "double submit converges on one run")
	assert.NotEqual(t, original.RunID, handles[0].RunID)
	assert.Equal(t, 2, h.runCount(t, ctx, source.ID))
	update := handles[0]

	during := h.classification(t, ctx, book.ID)
	assert.Equal(t, domain.BookAnalyzed, during.Evidence, "the published analysis stays in effect while the update runs")
	assert.Equal(t, domain.CurrentReadingEligible, during.Eligibility)
	assert.Equal(t, original.RunID, h.publishedRun(t, ctx, book.ID))

	gate <- errors.New("NLP unavailable")
	failed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateDiscarded, failed.State)
	afterFailure := h.classification(t, ctx, book.ID)
	assert.Equal(t, domain.BookAnalyzed, afterFailure.Evidence, "a failed update leaves the evidence analyzed")
	assert.Equal(t, domain.CurrentReadingEligible, afterFailure.Eligibility)
	assert.Equal(t, original.RunID, h.publishedRun(t, ctx, book.ID))

	retried, err := h.service.Retry(ctx, h.owner, update.ID)
	require.NoError(t, err)
	assert.Equal(t, update.RunID, retried.RunID, "job retry reruns the same update run")
	gate <- nil
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, book.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond, "the update publishes and replaces the old evidence")
	assert.Equal(t, 2, h.runCount(t, ctx, source.ID))

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, offers, "the replacement is current")
	type decision struct {
		Start, End int
		Lemma      string
		Excluded   bool
	}
	decisionsOn := func(runID string) []decision {
		rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, end_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
			WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND source_document_id=$4 ORDER BY start_offset`, h.owner, book.ID, runID, documentID)
		require.NoError(t, err)
		defer rows.Close()
		var found []decision
		for rows.Next() {
			var d decision
			require.NoError(t, rows.Scan(&d.Start, &d.End, &d.Lemma, &d.Excluded))
			found = append(found, d)
		}
		require.NoError(t, rows.Err())
		return found
	}
	assert.Equal(t, []decision{{0, 3, "tagen", false}, {10, 14, "", true}}, decisionsOn(update.RunID),
		"matched decisions carry; the absorbed correction and the changed-lemma correction do not")
	assert.Equal(t, []decision{{0, 3, "tagen", false}, {4, 9, "guten", false}, {10, 14, "", true}, {15, 19, "enden", false}}, decisionsOn(original.RunID),
		"decisions on the earlier analysis are not rewritten")
	var newCorpusID, copiedProfile, copiedVersion string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT r.corpus_id::text, o.normalization_profile, o.normalization_version FROM analysis_runs r
		JOIN occurrence_lemma_corrections o ON o.owner_id=r.owner_id AND o.analysis_run_id=r.id AND o.start_offset=0
		WHERE r.owner_id=$1 AND r.id=$2`, h.owner, update.RunID).Scan(&newCorpusID, &copiedProfile, &copiedVersion))
	assert.NotEqual(t, corpusID, newCorpusID)
	assert.Equal(t, "casefold", copiedProfile, "the copy keeps the decision's normalization metadata")
	assert.Equal(t, "1", copiedVersion)
	var carriedCount, totalCount int
	var previous string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT carried, total, previous_analysis_run_id::text FROM analysis_decision_carry_overs WHERE owner_id=$1 AND analysis_run_id=$2`,
		h.owner, update.RunID).Scan(&carriedCount, &totalCount, &previous))
	assert.Equal(t, 3, carriedCount, "two copied and one absorbed")
	assert.Equal(t, 4, totalCount)
	assert.Equal(t, original.RunID, previous)
	var tagen, tag int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FILTER (WHERE canonical_lemma='tagen'), count(*) FILTER (WHERE canonical_lemma='tag') FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`,
		h.owner, book.ID, update.RunID).Scan(&tagen, &tag))
	assert.Equal(t, 1, tagen, "the new run's Browse counts already reflect the copied correction")
	assert.Zero(t, tag)
	var excluded int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND canonical_lemma='wort'`,
		h.owner, book.ID, update.RunID).Scan(&excluded))
	assert.Zero(t, excluded, "and the copied exclusion")
	replayed, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, offer.PublishedRunID, offer.Target.Key())
	require.ErrorIs(t, err, domain.ErrAnalysisUpdateChanged, "a replayed confirmation sees the refreshed state")
	assert.Zero(t, replayed)
}

func TestAnalysisUpdateCandidatesNothingWhenTheCurrentIdentityIsUnknown(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-unknown")
	book, source, original := h.analyzedToReadBook(t, ctx, "unknown")
	h.pipeline.set("2", "2")
	target := domain.AnalysisUpdateTarget{AnalyzerName: snapshotAnalyzerName, AnalyzerVersion: snapshotAnalyzerVersion, NormalizationProfile: "casefold", NormalizationVersion: "2"}.Key()

	for name, configure := range map[string]func(){
		"unreachable": func() { h.pipeline.unreadable = true },
		"not ready":   func() { h.pipeline.notReady = true },
	} {
		t.Run(name, func(t *testing.T) {
			h.pipeline.mu.Lock()
			h.pipeline.unreadable, h.pipeline.notReady = false, false
			configure()
			h.pipeline.mu.Unlock()
			offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
			require.NoError(t, err)
			assert.Empty(t, offers)
			_, err = h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, original.RunID, target)
			require.ErrorIs(t, err, domain.ErrAnalysisUpdateChanged)
		})
	}
	without := NewService(h.store.Pool(), h.service.client)
	offers, err := without.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, offers, "a service without capabilities treats every Book as current")
	assert.Equal(t, 1, h.runCount(t, ctx, source.ID))
}

func TestAnalysisUpdateCandidatesDeriveTheSnapshotSelection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-selection")

	_, regularSource, regular := h.analyzedToReadBook(t, ctx, "regular")
	assert.Equal(t, snapshotConfigIdentity, h.runConfigIdentity(t, ctx, regular.RunID))

	book, err := h.store.CreateBook(ctx, domain.Book{OwnerID: h.owner, Title: "Gutenberg selection", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	texts := []string{
		"Preamble.\n\n*** START OF THE PROJECT GUTENBERG EBOOK X ***\n\nBook one.",
		"Book two.",
		"*** END OF THE PROJECT GUTENBERG EBOOK X ***\n\nLicence.",
		"back",
	}
	manifestIDs := []string{"pg-header", "chapter", "pg-footer", "illustration"}
	fullText := strings.Join(texts, "\n\n")
	units := make([]domain.ExtractedUnit, len(texts))
	var start uint64
	for i, text := range texts {
		end := start + uint64(len([]rune(text)))
		units[i] = domain.ExtractedUnit{
			ID: domain.EPUBUnitID(uint64(i), manifestIDs[i]), Order: uint64(i), SpineIndex: uint64(i),
			ManifestID: manifestIDs[i], SourceHref: manifestIDs[i] + ".xhtml", ResolvedHref: manifestIDs[i] + ".xhtml",
			Text: text, StartOffset: start, EndOffset: end, MediaType: "application/xhtml+xml", Linear: true,
		}
		start = end + 2
	}
	source, err := putAnalysisSourceWithUnits(ctx, h.store, h.owner, "gutenberg-selection", book.Title, fullText, "sha256:gutenberg-selection", units)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner, book.ID, source.ID))
	handle, err := h.service.SubmitReadingBookAnalysis(ctx, h.owner, book.ID, source.ID)
	require.NoError(t, err)
	status, err := h.service.Wait(ctx, h.owner, handle.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State, status.Error)
	assert.Equal(t, distributorConfigIdentity, h.runConfigIdentity(t, ctx, handle.RunID))

	// Simulate a Book published before Distributor selection existed.
	_, err = h.store.Pool().Exec(ctx, `UPDATE analysis_runs SET config_identity=$3 WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID, snapshotConfigIdentity)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID, regularSource.ID})
	require.NoError(t, err)
	require.Contains(t, offers, source.ID, "the Gutenberg snapshot now selects differently")
	assert.Equal(t, handle.RunID, offers[source.ID].PublishedRunID)
	assert.NotContains(t, offers, regularSource.ID, "a non-Gutenberg snapshot keeps the default identity")
}

func (h analysisUpdateHarness) runConfigIdentity(t *testing.T, ctx context.Context, runID string) string {
	t.Helper()
	var identity string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT config_identity FROM analysis_runs WHERE owner_id=$1 AND id=$2`, h.owner, runID).Scan(&identity))
	return identity
}

func TestAnalysisUpdateCandidatesDeriveConventionAncillarySelection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-convention")

	_, regularSource, _ := h.analyzedToReadBook(t, ctx, "regular")
	book, err := h.store.CreateBook(ctx, domain.Book{OwnerID: h.owner, Title: "Convention selection", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	texts := []string{"Titelblatt.", "Erstes Kapitel.", "Zweites Kapitel."}
	manifestIDs := []string{"title", "chapter-1", "chapter-2"}
	fullText := strings.Join(texts, "\n\n")
	units := make([]domain.ExtractedUnit, len(texts))
	var start uint64
	for i, text := range texts {
		end := start + uint64(len([]rune(text)))
		units[i] = domain.ExtractedUnit{
			ID: domain.EPUBUnitID(uint64(i), manifestIDs[i]), Order: uint64(i), SpineIndex: uint64(i),
			ManifestID: manifestIDs[i], SourceHref: manifestIDs[i] + ".xhtml", ResolvedHref: manifestIDs[i] + ".xhtml",
			Text: text, StartOffset: start, EndOffset: end, MediaType: "application/xhtml+xml", Linear: true,
		}
		start = end + 2
	}
	units[0].ConventionAncillary = true
	source, err := putAnalysisSourceWithUnits(ctx, h.store, h.owner, "convention-selection", book.Title, fullText, "sha256:convention-selection", units)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner, book.ID, source.ID))
	handle, err := h.service.SubmitReadingBookAnalysis(ctx, h.owner, book.ID, source.ID)
	require.NoError(t, err)
	status, err := h.service.Wait(ctx, h.owner, handle.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State, status.Error)
	assert.Equal(t, conventionConfigIdentity, h.runConfigIdentity(t, ctx, handle.RunID))

	// Simulate a Book published before convention-declared Ancillary text
	// selection existed.
	_, err = h.store.Pool().Exec(ctx, `UPDATE analysis_runs SET config_identity=$3 WHERE owner_id=$1 AND id=$2`, h.owner, handle.RunID, snapshotConfigIdentity)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID, regularSource.ID})
	require.NoError(t, err)
	require.Contains(t, offers, source.ID, "the marked snapshot now selects under the convention identity")
	assert.Equal(t, handle.RunID, offers[source.ID].PublishedRunID)
	assert.NotContains(t, offers, regularSource.ID, "a snapshot without marked units keeps the default identity")

	offer := offers[source.ID]
	updated, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	updatedStatus, err := h.service.Wait(ctx, h.owner, updated.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, updatedStatus.State, updatedStatus.Error)
	assert.NotEqual(t, handle.RunID, updated.RunID)
	assert.Equal(t, conventionConfigIdentity, h.runConfigIdentity(t, ctx, updated.RunID))

	var details []byte
	require.NoError(t, h.store.Pool().QueryRow(ctx, `
		SELECT details FROM processing_history
		WHERE owner_id=$1 AND operation='analysis' AND status='complete'
		  AND corpus_id=(SELECT corpus_id FROM analysis_runs WHERE owner_id=$1 AND id=$2)`,
		h.owner, updated.RunID).Scan(&details))
	var provenance map[string]any
	require.NoError(t, json.Unmarshal(details, &provenance))
	assert.Equal(t, []any{units[0].ID}, provenance["convention_excluded_unit_ids"])
	assert.Empty(t, provenance["markup_convention"], "the base snapshot records no matched convention")
}

// TestReclamStructureAdoptionAnalysesUnderConventionIdentityAndPreConventionRunOffersUpdate
// holds that adopting the Reclam extraction that declares Ancillary text
// directly queues an analysis under the derived convention selection identity,
// analysing only the play units and recording provenance; and that a published
// run on that adopted snapshot which predates convention selection (its
// recorded config identity is the default, as an older published run's would
// be) is offered an Analysis update to that identity.
func TestReclamStructureAdoptionAnalysesUnderConventionIdentityAndPreConventionRunOffersUpdate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	update := newAnalysisUpdateHarness(t, ctx, "analysis-update-reclam-ancillary")
	h := structureAdoptionHarness{store: update.store, pool: update.store.Pool(), service: update.service, owner: domain.User{ID: update.owner}}

	data := reclamAncillaryStructureEPUB(t)
	source, book := h.putV2OldSetBookSource(t, ctx, "reclam-ancillary-analysis", data, "epub-structure/2")
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)
	adopted, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)
	status, err := h.service.Wait(ctx, h.owner.ID, adopted.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State, status.Error)
	require.Eventually(t, func() bool { return update.publishedRun(t, ctx, book.ID) == adopted.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, conventionConfigIdentity, update.runConfigIdentity(t, ctx, adopted.RunID))

	markedIDs := []any{
		domain.EPUBUnitID(0, "title"),
		domain.EPUBUnitID(2, "contents"),
		domain.EPUBUnitID(4, "note"),
	}
	assertAnalysisScope := func(runID string) {
		t.Helper()
		var details []byte
		require.NoError(t, update.store.Pool().QueryRow(ctx, `
			SELECT details FROM processing_history
			WHERE owner_id=$1 AND operation='analysis' AND status='complete'
			  AND corpus_id=(SELECT corpus_id FROM analysis_runs WHERE owner_id=$1 AND id=$2)`,
			h.owner.ID, runID).Scan(&details))
		var provenance map[string]any
		require.NoError(t, json.Unmarshal(details, &provenance))
		assert.Equal(t, markedIDs, provenance["convention_excluded_unit_ids"])
		assert.Equal(t, "reclam/3", provenance["markup_convention"])

		rows, err := update.store.Pool().Query(ctx, `
			SELECT DISTINCT unit_id FROM corpus_sentences
			WHERE owner_id=$1 AND analysis_run_id=$2 ORDER BY unit_id`, h.owner.ID, runID)
		require.NoError(t, err)
		defer rows.Close()
		var analyzed []string
		for rows.Next() {
			var unitID string
			require.NoError(t, rows.Scan(&unitID))
			analyzed = append(analyzed, unitID)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []string{
			domain.EPUBUnitID(1, "play1"),
			domain.EPUBUnitID(3, "play2"),
		}, analyzed, "marked units are excluded and play units remain")
	}
	assertAnalysisScope(adopted.RunID)

	// Simulate a published analysis predating convention-declared Ancillary
	// selection on the adopted snapshot: it recorded the default identity.
	_, err = update.store.Pool().Exec(ctx, `UPDATE analysis_runs SET config_identity=$3 WHERE owner_id=$1 AND id=$2`, h.owner.ID, adopted.RunID, snapshotConfigIdentity)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
	require.NoError(t, err)
	offer, found := offers[source.ID]
	require.True(t, found, "the adopted snapshot now selects under the convention identity")
	assert.Equal(t, adopted.RunID, offer.PublishedRunID)

	updated, err := h.service.SubmitAnalysisUpdate(ctx, h.owner.ID, book.ID, source.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	require.NotEqual(t, adopted.RunID, updated.RunID)
	updatedStatus, err := h.service.Wait(ctx, h.owner.ID, updated.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, updatedStatus.State, updatedStatus.Error)
	assert.Equal(t, conventionConfigIdentity, update.runConfigIdentity(t, ctx, updated.RunID))
	assertAnalysisScope(updated.RunID)
}

func TestAnalysisUpdateIsOfferedToEveryBookInReading(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-eligibility")
	current, currentSource, currentRun := h.analyzedToReadBook(t, ctx, "current")
	_, inboxSource, _ := h.analyzedToReadBook(t, ctx, "inbox")
	h.pipeline.set("2", "2")
	target := domain.AnalysisUpdateTarget{AnalyzerName: snapshotAnalyzerName, AnalyzerVersion: snapshotAnalyzerVersion, NormalizationProfile: "casefold", NormalizationVersion: "2"}.Key()

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{currentSource.ID, inboxSource.ID})
	require.NoError(t, err)
	assert.Len(t, offers, 2, "offers are raw identity differences; the classification decides eligibility")

	handle, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, current.ID, currentSource.ID, currentRun.RunID, target)
	require.NoError(t, err, "the Current reading may update its analysis")
	assert.NotEqual(t, currentRun.RunID, handle.RunID)
	assert.Equal(t, 2, h.runCount(t, ctx, currentSource.ID))
	_, err = h.service.SubmitAnalysisUpdate(ctx, h.owner, current.ID, inboxSource.ID, currentRun.RunID, target)
	require.Error(t, err, "a source of another Book is refused")
	assert.Equal(t, 2, h.runCount(t, ctx, currentSource.ID))
	assert.Equal(t, 1, h.runCount(t, ctx, inboxSource.ID))
}

// TestRaisedGermanNormalizationVersionOffersAnAnalysisUpdateThatCarriesCorrections
// holds that a Book analysed under German's earlier normalization version (9)
// is offered an Analysis update against the raised one (10) that adds Named
// entities (ADR 0148), and that its Lemma corrections and exclusion carry over
// to the replacement run, whose analysis holds a Multiword token and a person
// entity that the replacement run stores. One correction is on the Multiword
// token's span: it applies to the span's first word, Gu (ADR 0150), so the
// update publishes and carries it.
func TestRaisedGermanNormalizationVersionOffersAnAnalysisUpdateThatCarriesCorrections(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-german")
	h.pipeline.mu.Lock()
	h.pipeline.profile = "german-standard-post-1996"
	h.pipeline.multiword = true
	h.pipeline.entities = true
	h.pipeline.mu.Unlock()
	h.pipeline.set("9", "9")
	book, source, original := h.analyzedToReadBook(t, ctx, "german")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err := h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,0,3,'tagen','german-standard-post-1996','9',false),
		      ($1,$2,$3,$4,$5,4,9,'gut','german-standard-post-1996','9',false),
		      ($1,$2,$3,$4,$5,10,14,NULL,NULL,NULL,true)`, h.owner, book.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current version is not offered an update")

	h.pipeline.set("10", "10")
	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
	require.NoError(t, err)
	require.Contains(t, offers, source.ID)
	offer := offers[source.ID]
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, "german-standard-post-1996", offer.Target.NormalizationProfile)
	assert.Equal(t, "10", offer.Target.NormalizationVersion)
	assert.Equal(t, 2, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, book.ID, source.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, book.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)

	rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY start_offset`, h.owner, book.ID, update.RunID)
	require.NoError(t, err)
	defer rows.Close()
	type carried struct {
		Start    int
		Lemma    string
		Excluded bool
	}
	var got []carried
	for rows.Next() {
		var c carried
		require.NoError(t, rows.Scan(&c.Start, &c.Lemma, &c.Excluded))
		got = append(got, c)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []carried{{0, "tagen", false}, {4, "gut", false}, {10, "", true}}, got, "the corrections and the exclusion carry over")

	var multiword int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM corpus_multiword_tokens WHERE owner_id=$1 AND analysis_run_id=$2 AND written_form='Guten' AND first_word_ordinal=1 AND last_word_ordinal=2`, h.owner, update.RunID).Scan(&multiword))
	assert.Equal(t, 1, multiword, "the replacement run stores the Multiword token")
	var entities int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM corpus_named_entities WHERE owner_id=$1 AND analysis_run_id=$2 AND first_word_ordinal=0 AND last_word_ordinal=0 AND type='person'`, h.owner, update.RunID).Scan(&entities))
	assert.Equal(t, 1, entities, "the replacement run stores the person entity")
	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, offers, "the replacement is current")
}

// TestRaisedItalianNormalizationVersionOffersAnAnalysisUpdateToItalianBooksOnly
// holds that an Italian Book analysed under the pre-profile unicode-casefold/1.5.0
// identity is offered an Analysis update when the shipped italian profile
// becomes current, while German, French and Greek Books stay current, and that
// the update carries the Italian Book's Lemma correction and Occurrence
// exclusion (ADR 0107, ADR 0126).
func TestRaisedItalianNormalizationVersionOffersAnAnalysisUpdateToItalianBooksOnly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-italian")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"it", "de", "fr", "el"}
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"it": {Name: "unicode-casefold", Version: "1.5.0"},
		"de": {Name: "german-standard-post-1996", Version: "16"},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
		"el": {Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion},
	}
	h.pipeline.mu.Unlock()

	italian, italianSource, original := h.analyzedToReadBookIn(t, ctx, "italian", "it")
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german", "de")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french", "fr")
	_, greekSource, _ := h.analyzedToReadBookIn(t, ctx, "greek", "el")
	sources := []string{italianSource.ID, germanSource.ID, frenchSource.ID, greekSource.ID}

	var analysedProfile, analysedVersion, analysedLanguage string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT a.normalization_profile, a.normalization_version, s.language
		FROM current_analysis_identity cai
		JOIN source_materials s ON s.owner_id=cai.owner_id AND s.id=cai.source_material_id
		JOIN corpora c ON c.owner_id=cai.owner_id AND c.id=cai.corpus_id
		JOIN normalized_corpus_artifacts a ON a.content_hash=c.artifact_hash
		WHERE cai.owner_id=$1 AND cai.book_id=$2`, h.owner, italian.ID).
		Scan(&analysedProfile, &analysedVersion, &analysedLanguage))
	assert.Equal(t, []string{"unicode-casefold", "1.5.0", "it"}, []string{analysedProfile, analysedVersion, analysedLanguage})

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err = h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,0,3,'etichetta','unicode-casefold','1.5.0',false),
		      ($1,$2,$3,$4,$5,10,14,NULL,NULL,NULL,true)`, h.owner, italian.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	h.pipeline.mu.Lock()
	h.pipeline.identities["it"] = analyzer.NormalizationProfile{
		Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion,
	}
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Italian Book is offered an update")
	offer, offered := offers[italianSource.ID]
	require.True(t, offered)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ItalianProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ItalianProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, italian.ID, italianSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, italian.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, italianSource.ID))

	type carried struct {
		Start    int
		Lemma    string
		Excluded bool
	}
	rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY start_offset`, h.owner, italian.ID, update.RunID)
	require.NoError(t, err)
	defer rows.Close()
	var got []carried
	for rows.Next() {
		var decision carried
		require.NoError(t, rows.Scan(&decision.Start, &decision.Lemma, &decision.Excluded))
		got = append(got, decision)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []carried{{0, "etichetta", false}, {10, "", true}}, got, "the correction and the exclusion carry over")

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "every Book is current again")
}

// TestRaisedFrenchNormalizationVersionOffersAnAnalysisUpdateToFrenchBooksOnly
// holds that a French Book analysed under the previous French version is
// offered an Analysis update when the shipped French profile advances, while
// German, Italian and Greek Books stay current, and that the update carries the
// French Book's Lemma correction and Occurrence exclusion (ADR 0107, ADR 0126).
func TestRaisedFrenchNormalizationVersionOffersAnAnalysisUpdateToFrenchBooksOnly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-french")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"fr", "de", "it", "el"}
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"fr": {Name: canonicalization.FrenchProfileName, Version: "4"},
		"de": {Name: "german-standard-post-1996", Version: "16"},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"el": {Name: "modern-greek", Version: "3"},
	}
	h.pipeline.mu.Unlock()

	french, frenchSource, original := h.analyzedToReadBookIn(t, ctx, "french-raise", "fr")
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-raise", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian-raise", "it")
	_, greekSource, _ := h.analyzedToReadBookIn(t, ctx, "greek-raise", "el")
	sources := []string{frenchSource.ID, germanSource.ID, italianSource.ID, greekSource.ID}

	var analysedProfile, analysedVersion, analysedLanguage string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT a.normalization_profile, a.normalization_version, s.language
		FROM current_analysis_identity cai
		JOIN source_materials s ON s.owner_id=cai.owner_id AND s.id=cai.source_material_id
		JOIN corpora c ON c.owner_id=cai.owner_id AND c.id=cai.corpus_id
		JOIN normalized_corpus_artifacts a ON a.content_hash=c.artifact_hash
		WHERE cai.owner_id=$1 AND cai.book_id=$2`, h.owner, french.ID).
		Scan(&analysedProfile, &analysedVersion, &analysedLanguage))
	assert.Equal(t, []string{canonicalization.FrenchProfileName, "4", "fr"}, []string{analysedProfile, analysedVersion, analysedLanguage})

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err = h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,0,3,'étiquette','french','4',false),
		      ($1,$2,$3,$4,$5,10,14,NULL,NULL,NULL,true)`, h.owner, french.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	h.pipeline.mu.Lock()
	h.pipeline.identities["fr"] = analyzer.NormalizationProfile{
		Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion,
	}
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the French Book is offered an update")
	offer, offered := offers[frenchSource.ID]
	require.True(t, offered)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.FrenchProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.FrenchProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, french.ID, frenchSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, french.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, frenchSource.ID))

	type carried struct {
		Start    int
		Lemma    string
		Excluded bool
	}
	rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY start_offset`, h.owner, french.ID, update.RunID)
	require.NoError(t, err)
	defer rows.Close()
	var got []carried
	for rows.Next() {
		var decision carried
		require.NoError(t, rows.Scan(&decision.Start, &decision.Lemma, &decision.Excluded))
		got = append(got, decision)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []carried{{0, "étiquette", false}, {10, "", true}}, got, "the correction and the exclusion carry over")

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "every Book is current again")
}

// TestRaisedFrenchNormalizationVersionFoldsSpellingVariantsOnUpdate holds that
// an existing French Book analysed under version 10 is offered an Analysis
// update when the spelling-variant table lands, that the update folds
// évènement into événement while preserving the raw lemma, and that the
// learner's Lemma correction and Occurrence exclusion carry over (ADR 0187 §5,
// ADR 0107, ADR 0126).
func TestRaisedFrenchNormalizationVersionFoldsSpellingVariantsOnUpdate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-french-spelling")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"fr", "de"}
	h.pipeline.french = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"fr": {Name: canonicalization.FrenchProfileName, Version: "10"},
		"de": {Name: "german-standard-post-1996", Version: "16"},
	}
	h.pipeline.mu.Unlock()

	const frenchText = "Cet évènement a changé."
	french, frenchSource, original := h.analyzedToReadBookTextIn(t, ctx, "french-spelling", "fr", frenchText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-spelling", "de")
	sources := []string{frenchSource.ID, germanSource.ID}

	var oldCanonical, oldRaw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=4`, h.owner, original.RunID).Scan(&oldCanonical, &oldRaw))
	assert.Equal(t, "évènement", oldCanonical, "the pre-version-11 analysis keeps the old spelling")
	assert.Equal(t, "évènement", oldRaw)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err = h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,0,3,'cet','french','10',false),
		      ($1,$2,$3,$4,$5,16,22,NULL,NULL,NULL,true)`, h.owner, french.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	h.pipeline.mu.Lock()
	h.pipeline.identities["fr"] = analyzer.NormalizationProfile{
		Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion,
	}
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the French Book is offered an update")
	offer, offered := offers[frenchSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.FrenchProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.FrenchProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, french.ID, frenchSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, french.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, frenchSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=4`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "événement", canonical, "the update folds the spelling variant")
	assert.Equal(t, "évènement", raw, "the raw lemma keeps the book's spelling")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=4`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "évènement", oldCanonical, "the earlier analysis is not rewritten")

	type carried struct {
		Start    int
		Lemma    string
		Excluded bool
	}
	rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY start_offset`, h.owner, french.ID, update.RunID)
	require.NoError(t, err)
	defer rows.Close()
	var got []carried
	for rows.Next() {
		var decision carried
		require.NoError(t, rows.Scan(&decision.Start, &decision.Lemma, &decision.Excluded))
		got = append(got, decision)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []carried{{0, "cet", false}, {16, "", true}}, got, "the correction and the exclusion carry over")
}

// TestRaisedGreekNormalizationVersionFoldsDoubletsOnUpdate holds that an
// existing Greek Book analysed under version 12 is offered an Analysis update
// when the doublet table lands, that the update folds μιλώ into μιλάω while
// preserving the raw lemma, and that the learner's Lemma correction and
// Occurrence exclusion carry over (ADR 0188 §3, ADR 0107, ADR 0126).
func TestRaisedGreekNormalizationVersionFoldsDoubletsOnUpdate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-greek-doublet")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de"}
	h.pipeline.greekDoublet = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "12"},
		"de": {Name: "german-standard-post-1996", Version: "16"},
	}
	h.pipeline.mu.Unlock()

	const greekText = "Μιλώ πολύ."
	greek, greekSource, original := h.analyzedToReadBookTextIn(t, ctx, "greek-doublet", "el", greekText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-doublet", "de")
	sources := []string{greekSource.ID, germanSource.ID}

	var oldCanonical, oldRaw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical, &oldRaw))
	assert.Equal(t, "μιλώ", oldCanonical, "the pre-version-13 analysis keeps the formal variant")
	assert.Equal(t, "μιλώ", oldRaw)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err = h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,5,9,'πολύσ','modern-greek','12',false),
		      ($1,$2,$3,$4,$5,9,10,NULL,NULL,NULL,true)`, h.owner, greek.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "μιλάω", canonical, "the update folds the formal doublet")
	assert.Equal(t, "μιλώ", raw, "the raw lemma keeps the book's spelling")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "μιλώ", oldCanonical, "the earlier analysis is not rewritten")

	type carried struct {
		Start    int
		Lemma    string
		Excluded bool
	}
	rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY start_offset`, h.owner, greek.ID, update.RunID)
	require.NoError(t, err)
	defer rows.Close()
	var got []carried
	for rows.Next() {
		var decision carried
		require.NoError(t, rows.Scan(&decision.Start, &decision.Lemma, &decision.Excluded))
		got = append(got, decision)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []carried{{5, "πολύσ", false}, {9, "", true}}, got, "the correction and the exclusion carry over")

	// ADR 0160 / D12: the folded identity has one eligible occurrence, and its
	// lemma and surface forms clear the Study frequency floor, so planning
	// reserves its material rather than dropping it as too rare.
	var occurrences int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT occurrence_count FROM vocabulary_browse_counts
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND canonical_lemma='μιλάω' AND upos='VERB'`,
		h.owner, greek.ID, update.RunID).Scan(&occurrences))
	assert.Equal(t, 1, occurrences, "μιλάω has an eligible occurrence in the new analysis")
	assert.True(t, domain.OccurrenceEligible("el", "μιλάω", "VERB", "root"))
	table := domain.StudyFrequencyTableFor("el")
	require.NotNil(t, table)
	assert.False(
		t,
		domain.StudyFrequencyBelowFloor(
			domain.WordItem("el", "μιλάω", domain.UPOSVerb, ""),
			[]string{"Μιλώ"},
			table,
		),
		"μιλάω and its surface μιλώ clear the Study frequency floor",
	)

	riverClient, err := river.NewClient(riverpgxv5.New(h.store.Pool()), &river.Config{})
	require.NoError(t, err)
	planner := study.NewService(h.store, riverClient, time.Now).WithReviewContexts(false)
	require.NoError(t, planner.PlanPreparation(ctx, h.owner, "el"))
	var materialState string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT state FROM study_material
		WHERE owner_id=$1 AND language='el' AND canonical_lemma='μιλάω' AND upos='VERB'`,
		h.owner).Scan(&materialState))
	assert.Equal(t, string(domain.StudyMaterialPending), materialState, "planning reserves μιλάω's material above the floor")
}

// TestRaisedGreekNormalizationVersionOffersAnAnalysisUpdateToGreekBooksOnly
// holds that a Greek Book analysed under the earlier Modern Greek
// normalization version is offered an Analysis update when the shipped
// modern-greek profile becomes current, while German, Italian and French Books
// stay current, and that the update carries the Greek Book's Lemma correction
// and Occurrence exclusion (ADR 0107, ADR 0126).
func TestRaisedGreekNormalizationVersionOffersAnAnalysisUpdateToGreekBooksOnly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-greek")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de", "it", "fr"}
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "6"},
		"de": {Name: canonicalization.GermanPost1996().Name(), Version: canonicalization.GermanPost1996().Version()},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
	}
	h.pipeline.mu.Unlock()

	greek, greekSource, original := h.analyzedToReadBookIn(t, ctx, "greek", "el")
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian", "it")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french", "fr")
	sources := []string{greekSource.ID, germanSource.ID, italianSource.ID, frenchSource.ID}

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err = h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,0,3,'ετικετα','modern-greek','6',false),
		      ($1,$2,$3,$4,$5,10,14,NULL,NULL,NULL,true)`, h.owner, greek.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)
	assert.Equal(t, 1, offer.OccurrenceExclusions)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	type carried struct {
		Start    int
		Lemma    string
		Excluded bool
	}
	rows, err := h.store.Pool().Query(ctx, `SELECT start_offset, COALESCE(canonical_lemma,''), excluded FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY start_offset`, h.owner, greek.ID, update.RunID)
	require.NoError(t, err)
	defer rows.Close()
	var got []carried
	for rows.Next() {
		var decision carried
		require.NoError(t, rows.Scan(&decision.Start, &decision.Lemma, &decision.Excluded))
		got = append(got, decision)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []carried{{0, "ετικετα", false}, {10, "", true}}, got, "the correction and the exclusion carry over")

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "every Book is current again")
}

// TestRaisedGreekNormalizationVersionMovesEidaToVlepo holds ADR 0188 §2 and
// §8 end to end for the dictionary-backed lemma repair. A Greek Book analysed
// under version 9 is offered an update against version 10. The update moves
// είδα from the invented έδω to βλέπω, keeps the raw lemma, carries a Lemma
// correction on another word, and leaves German, Italian and French Books
// untouched.
func TestRaisedGreekNormalizationVersionMovesEidaToVlepo(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-greek-lemma")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de", "it", "fr"}
	h.pipeline.greek = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "9"},
		"de": {Name: canonicalization.GermanPost1996().Name(), Version: canonicalization.GermanPost1996().Version()},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
	}
	h.pipeline.mu.Unlock()

	const greekText = "είδα τον πατέρα"
	greek, greekSource, original := h.analyzedToReadBookTextIn(t, ctx, "greek-eida", "el", greekText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-eida", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian-eida", "it")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french-eida", "fr")
	sources := []string{greekSource.ID, germanSource.ID, italianSource.ID, frenchSource.ID}

	var oldCanonical string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "έδω", oldCanonical, "the pre-version-10 analysis keeps the invented lemma")

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err := h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,9,15,'πατέρασ','modern-greek','9',false)`, h.owner, greek.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.greekFixed = true
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.NotContains(t, offers, italianSource.ID)
	assert.NotContains(t, offers, frenchSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "βλέπω", canonical, "the update moves είδα to its dictionary headword")
	assert.Equal(t, "έδω", raw, "the raw lemma is preserved")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "έδω", oldCanonical, "the earlier analysis is not rewritten")

	var carried string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND start_offset=9`, h.owner, greek.ID, update.RunID).Scan(&carried))
	assert.Equal(t, "πατέρασ", carried, "the Lemma correction on another word carries over")
}

// TestRaisedGreekNormalizationVersionMovesIpieToPino holds ADR 0188 §2 end to
// end for the reviewed lemma-exception table. A Greek Book analysed under
// version 11 is offered an update against version 12. The update moves ήπιε
// from the wrong real headword θέτω to πίνω, keeps the raw lemma, and leaves
// German, Italian and French Books untouched.
func TestRaisedGreekNormalizationVersionMovesIpieToPino(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-greek-exception")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de", "it", "fr"}
	h.pipeline.greekException = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "11"},
		"de": {Name: canonicalization.GermanPost1996().Name(), Version: canonicalization.GermanPost1996().Version()},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
	}
	h.pipeline.mu.Unlock()

	const greekText = "ήπιε"
	greek, greekSource, original := h.analyzedToReadBookTextIn(t, ctx, "greek-ipie", "el", greekText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-ipie", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian-ipie", "it")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french-ipie", "fr")
	sources := []string{greekSource.ID, germanSource.ID, italianSource.ID, frenchSource.ID}

	var oldCanonical string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "θέτω", oldCanonical, "the pre-version-12 analysis keeps the wrong real headword")

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.greekExceptionFixed = true
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.NotContains(t, offers, italianSource.ID)
	assert.NotContains(t, offers, frenchSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "πίνω", canonical, "the update moves ήπιε to its reviewed headword")
	assert.Equal(t, "θέτω", raw, "the raw lemma is preserved")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "θέτω", oldCanonical, "the earlier analysis is not rewritten")
}

// TestRaisedGreekNormalizationVersionMovesKourasmenosToItsParticipleHeadword
// holds ADR 0188 §4 and §8 end to end for the lexicalised participles. A Greek
// Book analysed under version 14 is offered an update against version 15. The
// update moves κουρασμένος from the verb κουράζω to the participle headword
// κουρασμένοσ, keeps the raw lemma, leaves German, Italian and French Books
// untouched, and planning reserves the new identity's material because it
// clears the Study frequency floor.
func TestRaisedGreekNormalizationVersionMovesKourasmenosToItsParticipleHeadword(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-greek-participle")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de", "it", "fr"}
	h.pipeline.greekParticiple = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "14"},
		"de": {Name: canonicalization.GermanPost1996().Name(), Version: canonicalization.GermanPost1996().Version()},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
	}
	h.pipeline.mu.Unlock()

	const greekText = "κουρασμένος"
	greek, greekSource, original := h.analyzedToReadBookTextIn(t, ctx, "greek-kourasmenos", "el", greekText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-kourasmenos", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian-kourasmenos", "it")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french-kourasmenos", "fr")
	sources := []string{greekSource.ID, germanSource.ID, italianSource.ID, frenchSource.ID}

	var oldCanonical string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "κουράζω", oldCanonical, "the pre-version-15 analysis keeps the verb")

	// The learner studies the verb; the update must leave its material alone.
	var materialID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state)
		VALUES ($1, 'el', 'κουράζω', 'VERB', 'pending') RETURNING id::text`, h.owner).Scan(&materialID))

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.greekParticipleFixed = true
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.NotContains(t, offers, italianSource.ID)
	assert.NotContains(t, offers, frenchSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "κουρασμένοσ", canonical, "the update moves the token to its participle headword")
	assert.Equal(t, "κουράζω", raw, "the raw lemma is preserved")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "κουράζω", oldCanonical, "the earlier analysis is not rewritten")

	var occurrences int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT occurrence_count FROM vocabulary_browse_counts
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND canonical_lemma='κουρασμένοσ' AND upos='VERB'`,
		h.owner, greek.ID, update.RunID).Scan(&occurrences))
	assert.Equal(t, 1, occurrences, "κουρασμένοσ has an eligible occurrence in the new analysis")
	assert.True(t, domain.OccurrenceEligible("el", "κουρασμένοσ", "VERB", "root"))
	table := domain.StudyFrequencyTableFor("el")
	require.NotNil(t, table)
	assert.GreaterOrEqual(t, table["κουρασμένοσ"], domain.StudyFrequencyFloor, "κουρασμένοσ clears the Study frequency floor")

	riverClient, err := river.NewClient(riverpgxv5.New(h.store.Pool()), &river.Config{})
	require.NoError(t, err)
	planner := study.NewService(h.store, riverClient, time.Now).WithReviewContexts(false)
	require.NoError(t, planner.PlanPreparation(ctx, h.owner, "el"))
	var participleState string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT state FROM study_material
		WHERE owner_id=$1 AND language='el' AND canonical_lemma='κουρασμένοσ' AND upos='VERB'`,
		h.owner).Scan(&participleState))
	assert.Equal(t, string(domain.StudyMaterialPending), participleState, "planning reserves the participle's material above the floor")
	var materialCount int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_material
		WHERE owner_id=$1 AND id=$2 AND language='el' AND canonical_lemma='κουράζω'`, h.owner, materialID).Scan(&materialCount))
	assert.Equal(t, 1, materialCount, "κουράζω keeps its Study material")

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "the replacement is current")
}

// TestRaisedGreekNormalizationVersionDropsEncliticAccentFromTheLemma holds
// ADR 0188 §2 and §8 end to end for the enclitic-accent rule. A Greek Book
// analysed under version 10 is offered an update against version 11. The update
// moves αυτοκίνητό from the enclitic identity to αυτοκίνητο, keeps the raw
// lemma, and leaves German, Italian and French Books untouched.
func TestRaisedGreekNormalizationVersionDropsEncliticAccentFromTheLemma(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-greek-enclitic")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de", "it", "fr"}
	h.pipeline.greekEnclitic = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "10"},
		"de": {Name: canonicalization.GermanPost1996().Name(), Version: canonicalization.GermanPost1996().Version()},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
	}
	h.pipeline.mu.Unlock()

	const greekText = "το αυτοκίνητό μου"
	greek, greekSource, original := h.analyzedToReadBookTextIn(t, ctx, "greek-enclitic", "el", greekText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-enclitic", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian-enclitic", "it")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french-enclitic", "fr")
	sources := []string{greekSource.ID, germanSource.ID, italianSource.ID, frenchSource.ID}

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	var oldCanonical string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=3`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "αυτοκίνητό", oldCanonical, "the pre-version-11 analysis keeps the enclitic accent")

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.greekFixed = true
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.NotContains(t, offers, italianSource.ID)
	assert.NotContains(t, offers, frenchSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=3`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "αυτοκίνητο", canonical, "the update drops the enclitic accent")
	assert.Equal(t, "αυτοκίνητό", raw, "the raw lemma is preserved")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=3`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "αυτοκίνητό", oldCanonical, "the earlier analysis is not rewritten")
}

// TestRaisedItalianNormalizationVersionMovesCeLHoFattaToFarcela holds ADR 0186
// §8 end to end for the procomplementari. An Italian Book analysed under version
// 13 is offered an update against version 14. The update moves fatta in ce
// l'ho fatta from fare to farcela, carries a Lemma correction on another word,
// and leaves the learner's Study progress and material for fare intact.
// farcela has an eligible occurrence and clears the Study frequency floor, so it
// enters Study under the normal rules. German and French Books get no offer.
func TestRaisedItalianNormalizationVersionMovesCeLHoFattaToFarcela(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-procomplementare")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"it", "de", "fr"}
	h.pipeline.italian = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"it": {Name: canonicalization.ItalianProfileName, Version: "13"},
		"de": {Name: "german-standard-post-1996", Version: "16"},
		"fr": {Name: "french", Version: "4"},
	}
	h.pipeline.mu.Unlock()

	const italianText = "ce l'ho fatta a superare l'esame"
	italian, italianSource, original := h.analyzedToReadBookTextIn(t, ctx, "italian-farcela", "it", italianText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-farcela", "de")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french-farcela", "fr")
	sources := []string{italianSource.ID, germanSource.ID, frenchSource.ID}

	var oldCanonical string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=8`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "fare", oldCanonical, "the pre-version-14 analysis keeps the base verb")

	// The learner studies fare and has its material; the update must not touch either.
	var materialID, progressID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state)
		VALUES ($1, 'it', 'fare', 'VERB', 'pending') RETURNING id::text`, h.owner).Scan(&materialID))
	introducedAt := time.Now().Add(-48 * time.Hour)
	dueAt := time.Now().Add(time.Hour)
	require.NoError(t, h.store.Pool().QueryRow(ctx, `INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id,
		introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
		VALUES ($1, 'it', 'fare', 'VERB', $2, $3, 'to do', 'review', $4, 30, 5, 30, 1, $3) RETURNING id::text`,
		h.owner, materialID, introducedAt, dueAt).Scan(&progressID))
	type fareSchedule struct {
		State          string
		Due            time.Time
		Stability      float64
		Difficulty     float64
		ScheduledDays  int
		Reps           int
		LastReview     time.Time
		LearnedMeaning string
		WithdrawnAt    *time.Time
	}
	readFareSchedule := func() fareSchedule {
		t.Helper()
		var schedule fareSchedule
		require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT state, due, stability, difficulty,
			scheduled_days, reps, last_review, learned_meaning, withdrawn_at
			FROM study_progress WHERE owner_id=$1 AND id=$2`, h.owner, progressID).Scan(
			&schedule.State, &schedule.Due, &schedule.Stability, &schedule.Difficulty,
			&schedule.ScheduledDays, &schedule.Reps, &schedule.LastReview,
			&schedule.LearnedMeaning, &schedule.WithdrawnAt))
		return schedule
	}
	fareBefore := readFareSchedule()

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err := h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,27,32,'esami','italian','13',false)`, h.owner, italian.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	h.pipeline.mu.Lock()
	h.pipeline.identities["it"] = analyzer.NormalizationProfile{
		Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion,
	}
	h.pipeline.rewritten = true
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Italian Book is offered an update")
	offer, offered := offers[italianSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.NotContains(t, offers, frenchSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ItalianProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ItalianProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, italian.ID, italianSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, italian.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, italianSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=8`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "farcela", canonical, "the update moves fatta to its Full lemma")
	assert.Equal(t, "fare", raw, "the raw lemma is preserved")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=8`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "fare", oldCanonical, "the earlier analysis is not rewritten")

	var carried string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND start_offset=27`, h.owner, italian.ID, update.RunID).Scan(&carried))
	assert.Equal(t, "esami", carried, "the Lemma correction on another word carries over")

	var progressCount, materialCount int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_progress
		WHERE owner_id=$1 AND id=$2 AND language='it' AND canonical_lemma='fare' AND withdrawn_at IS NULL`, h.owner, progressID).Scan(&progressCount))
	assert.Equal(t, 1, progressCount, "fare keeps its Study progress")
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_material
		WHERE owner_id=$1 AND id=$2 AND language='it' AND canonical_lemma='fare'`, h.owner, materialID).Scan(&materialCount))
	assert.Equal(t, 1, materialCount, "fare keeps its Study material")
	assert.Equal(t, fareBefore, readFareSchedule(), "the update leaves fare's scheduling state untouched")

	var occurrences int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT occurrence_count FROM vocabulary_browse_counts
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND canonical_lemma='farcela' AND upos='VERB'`,
		h.owner, italian.ID, update.RunID).Scan(&occurrences))
	assert.Equal(t, 1, occurrences, "farcela has an eligible occurrence in the new analysis")
	assert.True(t, domain.OccurrenceEligible("it", "farcela", "VERB", "root"))
	table := domain.StudyFrequencyTableFor("it")
	require.NotNil(t, table)
	assert.GreaterOrEqual(t, table["farcela"], domain.StudyFrequencyFloor, "farcela clears the Study frequency floor")

	// The Study frequency floor runs in planning, not in the candidate read:
	// plan under the replacement analysis and assert farcela reserved
	// preparation material while fare's scheduling state stayed as it was.
	riverClient, err := river.NewClient(riverpgxv5.New(h.store.Pool()), &river.Config{})
	require.NoError(t, err)
	planner := study.NewService(h.store, riverClient, time.Now).WithReviewContexts(false)
	require.NoError(t, planner.PlanPreparation(ctx, h.owner, "it"))
	var farcelaState string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT state FROM study_material
		WHERE owner_id=$1 AND language='it' AND canonical_lemma='farcela' AND upos='VERB'`,
		h.owner).Scan(&farcelaState))
	assert.Equal(t, string(domain.StudyMaterialPending), farcelaState, "planning reserves farcela's material above the floor")
	assert.Equal(t, fareBefore, readFareSchedule(), "planning leaves fare's scheduling state untouched")

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "the replacement is current")
}

// TestRaisedGreekNormalizationVersionMovesXathiKaToChanomai holds ADR 0188 §1
// and §8 end to end for an opaque mediopassive. A Greek Book analysed under
// version 12 is offered an update against version 14. The update moves Χάθηκα
// from its active χάνω to the Full lemma χάνομαι, keeps the raw lemma, carries a
// Lemma correction on another word, and leaves the learner's Study progress and
// material for χάνω intact. χάνομαι has an eligible occurrence and clears the
// Study frequency floor, so it enters Study under the normal rules. German,
// Italian and French Books get no offer.
func TestRaisedGreekNormalizationVersionMovesXathiKaToChanomai(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newAnalysisUpdateHarness(t, ctx, "analysis-update-mediopassive")
	h.pipeline.mu.Lock()
	h.pipeline.languages = []string{"el", "de", "it", "fr"}
	h.pipeline.greekMediopassive = true
	h.pipeline.identities = map[string]analyzer.NormalizationProfile{
		"el": {Name: canonicalization.ModernGreekProfileName, Version: "12"},
		"de": {Name: canonicalization.GermanPost1996().Name(), Version: canonicalization.GermanPost1996().Version()},
		"it": {Name: canonicalization.ItalianProfileName, Version: canonicalization.ItalianProfileVersion},
		"fr": {Name: canonicalization.FrenchProfileName, Version: canonicalization.FrenchProfileVersion},
	}
	h.pipeline.mu.Unlock()

	const greekText = "Χάθηκα στα στενά"
	greek, greekSource, original := h.analyzedToReadBookTextIn(t, ctx, "greek-mediopassive", "el", greekText)
	_, germanSource, _ := h.analyzedToReadBookIn(t, ctx, "german-mediopassive", "de")
	_, italianSource, _ := h.analyzedToReadBookIn(t, ctx, "italian-mediopassive", "it")
	_, frenchSource, _ := h.analyzedToReadBookIn(t, ctx, "french-mediopassive", "fr")
	sources := []string{greekSource.ID, germanSource.ID, italianSource.ID, frenchSource.ID}

	var oldCanonical string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "χάνω", oldCanonical, "the pre-version-14 analysis keeps the active verb")

	// The learner studies χάνω and has its material; the update must not touch either.
	var materialID, progressID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state)
		VALUES ($1, 'el', 'χάνω', 'VERB', 'pending') RETURNING id::text`, h.owner).Scan(&materialID))
	introducedAt := time.Now().Add(-48 * time.Hour)
	dueAt := time.Now().Add(time.Hour)
	require.NoError(t, h.store.Pool().QueryRow(ctx, `INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id,
		introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
		VALUES ($1, 'el', 'χάνω', 'VERB', $2, $3, 'to lose', 'review', $4, 30, 5, 30, 1, $3) RETURNING id::text`,
		h.owner, materialID, introducedAt, dueAt).Scan(&progressID))
	type chanSchedule struct {
		State          string
		Due            time.Time
		Stability      float64
		Difficulty     float64
		ScheduledDays  int
		Reps           int
		LastReview     time.Time
		LearnedMeaning string
		WithdrawnAt    *time.Time
	}
	readChanSchedule := func() chanSchedule {
		t.Helper()
		var schedule chanSchedule
		require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT state, due, stability, difficulty,
			scheduled_days, reps, last_review, learned_meaning, withdrawn_at
			FROM study_progress WHERE owner_id=$1 AND id=$2`, h.owner, progressID).Scan(
			&schedule.State, &schedule.Due, &schedule.Stability, &schedule.Difficulty,
			&schedule.ScheduledDays, &schedule.Reps, &schedule.LastReview,
			&schedule.LearnedMeaning, &schedule.WithdrawnAt))
		return schedule
	}
	chanBefore := readChanSchedule()

	var corpusID, documentID string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT corpus_id::text FROM analysis_runs WHERE id=$1`, original.RunID).Scan(&corpusID))
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT unit_id FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner, original.RunID).Scan(&documentID))
	_, err := h.store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,11,16,'στενό','modern-greek','12',false)`, h.owner, greek.ID, corpusID, original.RunID, documentID)
	require.NoError(t, err)

	offers, err := h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "an analysis under the current identity is not offered an update")

	h.pipeline.mu.Lock()
	h.pipeline.identities["el"] = analyzer.NormalizationProfile{
		Name: canonicalization.ModernGreekProfileName, Version: canonicalization.ModernGreekProfileVersion,
	}
	h.pipeline.greekMediopassiveFixed = true
	h.pipeline.mu.Unlock()

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	require.Len(t, offers, 1, "only the Greek Book is offered an update")
	offer, offered := offers[greekSource.ID]
	require.True(t, offered)
	assert.NotContains(t, offers, germanSource.ID)
	assert.NotContains(t, offers, italianSource.ID)
	assert.NotContains(t, offers, frenchSource.ID)
	assert.Equal(t, original.RunID, offer.PublishedRunID)
	assert.Equal(t, canonicalization.ModernGreekProfileName, offer.Target.NormalizationProfile)
	assert.Equal(t, canonicalization.ModernGreekProfileVersion, offer.Target.NormalizationVersion)
	assert.Equal(t, 1, offer.LemmaCorrections)

	update, err := h.service.SubmitAnalysisUpdate(ctx, h.owner, greek.ID, greekSource.ID, offer.PublishedRunID, offer.Target.Key())
	require.NoError(t, err)
	completed, err := h.service.Wait(ctx, h.owner, update.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, completed.State, completed.Error)
	require.Eventually(t, func() bool { return h.publishedRun(t, ctx, greek.ID) == update.RunID }, 10*time.Second, 25*time.Millisecond)
	assert.Equal(t, 2, h.runCount(t, ctx, greekSource.ID))

	var canonical, raw string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma, raw_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, update.RunID).Scan(&canonical, &raw))
	assert.Equal(t, "χάνομαι", canonical, "the update moves Χάθηκα to its Full lemma")
	assert.Equal(t, "χάνω", raw, "the raw lemma is preserved")

	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM corpus_tokens
		WHERE owner_id=$1 AND analysis_run_id=$2 AND start_offset=0`, h.owner, original.RunID).Scan(&oldCanonical))
	assert.Equal(t, "χάνω", oldCanonical, "the earlier analysis is not rewritten")

	var carried string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT canonical_lemma FROM occurrence_lemma_corrections
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND start_offset=11`, h.owner, greek.ID, update.RunID).Scan(&carried))
	assert.Equal(t, "στενό", carried, "the Lemma correction on another word carries over")

	var progressCount, materialCount int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_progress
		WHERE owner_id=$1 AND id=$2 AND language='el' AND canonical_lemma='χάνω' AND withdrawn_at IS NULL`, h.owner, progressID).Scan(&progressCount))
	assert.Equal(t, 1, progressCount, "χάνω keeps its Study progress")
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_material
		WHERE owner_id=$1 AND id=$2 AND language='el' AND canonical_lemma='χάνω'`, h.owner, materialID).Scan(&materialCount))
	assert.Equal(t, 1, materialCount, "χάνω keeps its Study material")
	assert.Equal(t, chanBefore, readChanSchedule(), "the update leaves χάνω's scheduling state untouched")

	var occurrences int
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT occurrence_count FROM vocabulary_browse_counts
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND canonical_lemma='χάνομαι' AND upos='VERB'`,
		h.owner, greek.ID, update.RunID).Scan(&occurrences))
	assert.Equal(t, 1, occurrences, "χάνομαι has an eligible occurrence in the new analysis")
	assert.True(t, domain.OccurrenceEligible("el", "χάνομαι", "VERB", "root"))
	table := domain.StudyFrequencyTableFor("el")
	require.NotNil(t, table)
	assert.GreaterOrEqual(t, table["χάνομαι"], domain.StudyFrequencyFloor, "χάνομαι clears the Study frequency floor")

	// The Study frequency floor runs in planning, not in the candidate read:
	// plan under the replacement analysis and assert χάνομαι reserved
	// preparation material while χάνω's scheduling state stayed as it was.
	riverClient, err := river.NewClient(riverpgxv5.New(h.store.Pool()), &river.Config{})
	require.NoError(t, err)
	planner := study.NewService(h.store, riverClient, time.Now).WithReviewContexts(false)
	require.NoError(t, planner.PlanPreparation(ctx, h.owner, "el"))
	var chanomaiState string
	require.NoError(t, h.store.Pool().QueryRow(ctx, `SELECT state FROM study_material
		WHERE owner_id=$1 AND language='el' AND canonical_lemma='χάνομαι' AND upos='VERB'`,
		h.owner).Scan(&chanomaiState))
	assert.Equal(t, string(domain.StudyMaterialPending), chanomaiState, "planning reserves χάνομαι's material above the floor")
	assert.Equal(t, chanBefore, readChanSchedule(), "planning leaves χάνω's scheduling state untouched")

	offers, err = h.service.AnalysisUpdateCandidates(ctx, h.owner, sources)
	require.NoError(t, err)
	assert.Empty(t, offers, "the replacement is current")
}
