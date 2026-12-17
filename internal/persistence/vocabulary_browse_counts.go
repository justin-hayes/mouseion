package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/selection"
)

// VocabularyBrowseCountBuilderVersion identifies how a Book's vocabulary
// browse counts are built. Version 8 adds the French function words non, point
// and que (#3903 / #3973) to the projection. Version 7 adds the Modern Greek
// function words (#3936) to the projection. Version 6 adds the Italian
// function words (#3876) to the projection. Version 5 drops the closed Ancient
// Greek and Latin function-word lists (ADR 0140) from the projection. Version
// 4 applies exact-snapshot speaker spans through selection.Project. Version 3
// derived counts only through selection.Project (ADR 0087). Version 2
// normalized identities like the projection in SQL; version 1 matched
// verbatim.
const VocabularyBrowseCountBuilderVersion = 8

var ErrBrowseCountDecisionsChanged = errors.New("occurrence decisions changed during Browse count rebuild")

type browseCountReadiness struct {
	ready    bool
	owner    string
	book     string
	source   string
	snapshot string
	run      string
	corpus   string
	language string
}

type browseCountIdentity struct {
	lemma         string
	upos          domain.UPOS
	discriminator string
}

// browseCountReadinessForDecision is called under the same per-Book advisory
// lock as count-build publication. Only an exact current projection is safe to
// update incrementally; every other state must be rebuilt.
func browseCountReadinessForDecision(ctx context.Context, tx pgx.Tx, owner, book string) (browseCountReadiness, error) {
	var result browseCountReadiness
	result.owner, result.book = owner, book
	err := tx.QueryRow(ctx, `SELECT cai.source_material_id::text,ar.snapshot_id::text,cai.analysis_run_id::text,cai.corpus_id::text,s.language,
		EXISTS(SELECT 1 FROM vocabulary_browse_count_readiness r WHERE r.owner_id=cai.owner_id AND r.book_id=cai.book_id
		  AND r.analysis_run_id=cai.analysis_run_id AND r.corpus_id=cai.corpus_id
		  AND r.language=s.language AND r.builder_version=$3)
		FROM current_analysis_identity cai JOIN source_materials s ON s.owner_id=cai.owner_id AND s.id=cai.source_material_id
		JOIN analysis_runs ar ON ar.owner_id=cai.owner_id AND ar.id=cai.analysis_run_id
		WHERE cai.owner_id=$1 AND cai.book_id=$2`, owner, book, VocabularyBrowseCountBuilderVersion).
		Scan(&result.source, &result.snapshot, &result.run, &result.corpus, &result.language, &result.ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return browseCountReadiness{}, fmt.Errorf("read exact Browse count readiness: %w", err)
	}
	return result, nil
}

// applyVocabularyBrowseDecisionDeltasTx keeps a ready projection in step with
// the decision rows in the same transaction. It re-projects only the
// occurrences of the affected identities (the old and new lemma of each
// decision), so its work is bounded by those identities, not by the Book.
func applyVocabularyBrowseDecisionDeltasTx(ctx context.Context, tx pgx.Tx, ready browseCountReadiness, decisions []domain.LemmaReviewDecision) error {
	affected := make(map[browseCountIdentity]struct{}, len(decisions)*2)
	lemmaSet := make(map[string]struct{}, len(decisions)*2)
	touch := func(identity selection.Identity) {
		if identity == (selection.Identity{}) {
			return
		}
		affected[browseCountIdentity{lemma: identity.CanonicalLemma, upos: identity.UPOS, discriminator: identity.LexicalDiscriminator}] = struct{}{}
		lemmaSet[identity.CanonicalLemma] = struct{}{}
	}
	// The old identity is the occurrence's effective identity before the
	// decision, including its lexical discriminator; the new identity is what
	// the decision leaves. Reusing selection's occurrence rule keeps a
	// discriminated homograph and its correction from touching each other.
	for _, decision := range decisions {
		touch(selection.ReviewIdentityNow(ready.language, decision.Occurrence))
		touch(selection.ReviewIdentityAfter(ready.language, decision.Occurrence, decision))
	}
	lemmas := make([]string, 0, len(lemmaSet))
	for lemma := range lemmaSet {
		lemmas = append(lemmas, lemma)
	}
	projected, err := projectBrowseCounts(ctx, tx, ready, lemmas, nil)
	if err != nil {
		return err
	}
	for identity := range affected {
		count, ok := projected[identity]
		if !ok {
			if _, err := tx.Exec(ctx, `DELETE FROM vocabulary_browse_counts
				WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 AND corpus_id=$4 AND canonical_lemma=$5 AND upos=$6 AND lexical_discriminator=$7`,
				ready.owner, ready.book, ready.run, ready.corpus, identity.lemma, identity.upos, identity.discriminator); err != nil {
				return fmt.Errorf("remove empty effective Browse identity: %w", err)
			}
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count,corrected,lexical_discriminator)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT(owner_id,book_id,analysis_run_id,canonical_lemma,upos,lexical_discriminator)
			DO UPDATE SET occurrence_count=excluded.occurrence_count,corrected=excluded.corrected`,
			ready.owner, ready.book, ready.language, ready.run, ready.corpus, identity.lemma, string(identity.upos), count.occurrences, count.corrected, identity.discriminator); err != nil {
			return fmt.Errorf("write effective Browse count: %w", err)
		}
	}
	return nil
}

func normalizedBrowseCountIdentity(lemma string, upos domain.UPOS) browseCountIdentity {
	return browseCountIdentity{lemma: strings.TrimSpace(lemma), upos: domain.UPOS(strings.ToUpper(strings.TrimSpace(string(upos))))}
}

type proposedOccurrence struct {
	unit       string
	start, end int64
}

type browseCountValue struct {
	occurrences int64
	corrected   bool
}

// projectBrowseCounts fetches persisted facts and lets selection.Project decide
// eligibility and effective identity. A non-nil lemmas list only narrows which
// token rows are fetched (by raw or corrected lemma); the returned counts are
// exact for every identity whose lemma is listed because Project judges each
// occurrence independently.
func projectBrowseCounts(ctx context.Context, tx pgx.Tx, scope browseCountReadiness, lemmas []string, proposed []domain.LemmaReviewDecision) (map[browseCountIdentity]browseCountValue, error) {
	analysis, decisions, err := loadBrowseCountFacts(ctx, tx, scope, lemmas, proposed)
	if err != nil {
		return nil, err
	}
	structure, err := LoadSnapshotStructure(ctx, tx, scope.owner, scope.source, scope.snapshot)
	if err != nil {
		return nil, fmt.Errorf("load Browse speaker structure: %w", err)
	}
	cfg := selection.DefaultConfig(scope.corpus)
	cfg.Structure = structure
	candidates, err := selection.Project(analysis, cfg, decisions)
	if err != nil {
		return nil, fmt.Errorf("project Browse counts: %w", err)
	}
	return browseCountValues(candidates, decisions), nil
}

// loadBrowseCountFacts loads the persisted token facts for scope's analysis and
// the occurrence decisions that selection.Project applies. Proposed decisions
// replace the persisted decision of the same occurrence, which previews a
// change without writing it.
func loadBrowseCountFacts(ctx context.Context, tx pgx.Tx, scope browseCountReadiness, lemmas []string, proposed []domain.LemmaReviewDecision) (analyzer.Result, []selection.OccurrenceDecision, error) {
	rows, err := queryBrowseCountFacts(ctx, tx, scope, lemmas)
	if err != nil {
		return analyzer.Result{}, nil, err
	}
	defer rows.Close()
	analysis, decisions, ordinals, tokenOrdinals, err := scanBrowseCountFacts(rows, scope, proposed)
	if err != nil {
		return analyzer.Result{}, nil, err
	}
	entities, err := queryBrowseCountNamedEntities(ctx, tx, scope)
	if err != nil {
		return analyzer.Result{}, nil, err
	}
	for index, ordinal := range ordinals {
		analysis.Sentences[index].Entities = entitiesAtLoadedOrdinals(entities[ordinal], tokenOrdinals[index])
	}
	return analysis, decisions, nil
}

// entitiesAtLoadedOrdinals maps stored entity spans onto the positions of the
// loaded tokens. A narrowed load carries only the words whose lemma it asked
// for, so a token's slice position is not its stored word ordinal; selection
// compares entity spans against token positions. An entity none of whose words
// is loaded contributes no span.
func entitiesAtLoadedOrdinals(entities []analyzer.NamedEntity, ordinals []uint32) []analyzer.NamedEntity {
	if len(entities) == 0 {
		return nil
	}
	mapped := make([]analyzer.NamedEntity, 0, len(entities))
	for _, entity := range entities {
		first, last := -1, -1
		for position, ordinal := range ordinals {
			if ordinal < entity.FirstWord || ordinal > entity.LastWord {
				continue
			}
			if first < 0 {
				first = position
			}
			last = position
		}
		if first < 0 {
			continue
		}
		mapped = append(mapped, analyzer.NamedEntity{FirstWord: uint32(first), LastWord: uint32(last), Type: entity.Type})
	}
	return mapped
}

// queryBrowseCountNamedEntities loads the analysis's Named entities by sentence.
// selection needs the person spans so a person name stays out of the projection
// (ADR 0148); a run analysed before entities existed has none.
func queryBrowseCountNamedEntities(ctx context.Context, tx pgx.Tx, scope browseCountReadiness) (map[int64][]analyzer.NamedEntity, error) {
	rows, err := tx.Query(ctx, `SELECT sentence_ordinal,first_word_ordinal,last_word_ordinal,type
FROM corpus_named_entities
WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3
ORDER BY sentence_ordinal,first_word_ordinal`,
		scope.owner, scope.run, scope.corpus)
	if err != nil {
		return nil, fmt.Errorf("load Browse named entities: %w", err)
	}
	defer rows.Close()
	entities := make(map[int64][]analyzer.NamedEntity)
	for rows.Next() {
		var sentenceOrdinal, firstWord, lastWord int64
		var entityType string
		if err := rows.Scan(&sentenceOrdinal, &firstWord, &lastWord, &entityType); err != nil {
			return nil, fmt.Errorf("scan Browse named entities: %w", err)
		}
		first, firstErr := checked.Uint32FromInt64(firstWord)
		last, lastErr := checked.Uint32FromInt64(lastWord)
		if firstErr != nil || lastErr != nil {
			return nil, errors.New("persisted named entity contains invalid ordinals")
		}
		entities[sentenceOrdinal] = append(entities[sentenceOrdinal], analyzer.NamedEntity{FirstWord: first, LastWord: last, Type: entityType})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read Browse named entities: %w", err)
	}
	return entities, nil
}

// queryBrowseCountFacts loads the persisted token facts and corrections for
// scope's analysis. A non-nil lemmas list narrows the token rows fetched by raw
// or corrected lemma.
func queryBrowseCountFacts(ctx context.Context, tx pgx.Tx, scope browseCountReadiness, lemmas []string) (pgx.Rows, error) {
	rows, err := tx.Query(ctx, `
SELECT s.sentence_ordinal,t.token_ordinal,s.unit_id,t.canonical_lemma,t.upos,t.dependency,t.start_offset,t.end_offset,d.canonical_lemma,COALESCE(d.excluded,false),t.lexical_discriminator
FROM corpus_tokens t
JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id
 AND s.corpus_id=t.corpus_id AND s.sentence_ordinal=t.sentence_ordinal
JOIN source_material_units u ON u.owner_id=$1 AND u.source_material_id=$3
 AND u.snapshot_id=$7 AND u.unit_id=s.unit_id
LEFT JOIN occurrence_lemma_corrections d ON d.owner_id=$1 AND d.book_id=$2
 AND d.analysis_run_id=t.analysis_run_id AND d.corpus_id=t.corpus_id
 AND d.source_document_id=s.unit_id AND d.start_offset=t.start_offset AND d.end_offset=t.end_offset
 AND `+spanDecisionWordOfT+`
WHERE t.owner_id=$1 AND t.analysis_run_id=$4 AND t.corpus_id=$5 AND t.language=$6
 AND ($8::text[] IS NULL OR btrim(t.canonical_lemma)=ANY($8) OR btrim(d.canonical_lemma)=ANY($8))
ORDER BY s.sentence_ordinal,t.token_ordinal`,
		scope.owner, scope.book, scope.source, scope.run, scope.corpus, scope.language, scope.snapshot, lemmas)
	if err != nil {
		return nil, fmt.Errorf("load Browse count facts: %w", err)
	}
	return rows, nil
}

// spanDecisionWordOfT holds when the corpus_tokens row aliased t is the word
// a stored occurrence decision on its span applies to (ADR 0150): the words of
// a Multiword token share its span, and the decision applies only to the
// span's first word. It is the SQL statement of selection's rule; the sqlc
// queries repeat it.
const spanDecisionWordOfT = `NOT EXISTS (SELECT 1 FROM corpus_tokens w
 WHERE w.analysis_run_id=t.analysis_run_id AND w.sentence_ordinal=t.sentence_ordinal
  AND w.owner_id=t.owner_id AND w.corpus_id=t.corpus_id
  AND w.start_offset=t.start_offset AND w.end_offset=t.end_offset
  AND w.token_ordinal<t.token_ordinal)`

// browseCountFact is one persisted token fact with the correction persisted for
// its occurrence, if any.
type browseCountFact struct {
	sentence      int64
	tokenOrdinal  int64
	unit          string
	lemma         string
	upos          domain.UPOS
	dependency    string
	start, end    int64
	correction    *string
	excluded      bool
	discriminator string
}

// scanBrowseCountFact reads one token fact row, wrapping a scan failure with the
// same message the scan used to report.
func scanBrowseCountFact(rows pgx.Rows) (browseCountFact, error) {
	var fact browseCountFact
	var upos string
	if err := rows.Scan(&fact.sentence, &fact.tokenOrdinal, &fact.unit, &fact.lemma, &upos, &fact.dependency, &fact.start, &fact.end, &fact.correction, &fact.excluded, &fact.discriminator); err != nil {
		return browseCountFact{}, fmt.Errorf("scan Browse count facts: %w", err)
	}
	fact.upos = domain.UPOS(upos)
	return fact, nil
}

// scanBrowseCountFacts builds the analyzer result and occurrence decisions from
// the persisted facts, applying each proposed decision in place of the
// occurrence's persisted decision.
func scanBrowseCountFacts(rows pgx.Rows, scope browseCountReadiness, proposed []domain.LemmaReviewDecision) (analyzer.Result, []selection.OccurrenceDecision, []int64, [][]uint32, error) {
	proposedByOccurrence := proposeBrowseCountDecisions(proposed)
	analysis := analyzer.Result{Language: scope.language}
	var decisions []selection.OccurrenceDecision
	var sentenceOrdinals []int64
	var tokenOrdinals [][]uint32
	// A proposed decision replaces the facts of every word at its span; only
	// one decision per span reaches selection, which applies it to the span's
	// first word.
	decided := make(map[selection.OccurrenceIdentity]bool)
	currentOrdinal := int64(-1)
	for rows.Next() {
		fact, err := scanBrowseCountFact(rows)
		if err != nil {
			return analyzer.Result{}, nil, nil, nil, err
		}
		applyProposedBrowseDecision(&fact, proposedByOccurrence)
		occurrence, err := appendBrowseCountFact(&analysis, &sentenceOrdinals, &tokenOrdinals, &currentOrdinal, fact)
		if err != nil {
			return analyzer.Result{}, nil, nil, nil, err
		}
		if !decided[occurrence] {
			decisions = appendBrowseCountDecision(decisions, decided, fact, occurrence)
		}
	}
	if err := rows.Err(); err != nil {
		return analyzer.Result{}, nil, nil, nil, fmt.Errorf("read Browse count facts: %w", err)
	}
	return analysis, decisions, sentenceOrdinals, tokenOrdinals, nil
}

// appendBrowseCountFact adds one persisted token to the analysis result and
// returns the occurrence identity it addresses. It groups tokens by sentence and
// records each token's stored ordinal, which a narrowed load needs to map entity
// spans onto the loaded positions.
func appendBrowseCountFact(analysis *analyzer.Result, sentenceOrdinals *[]int64, tokenOrdinals *[][]uint32, currentOrdinal *int64, fact browseCountFact) (selection.OccurrenceIdentity, error) {
	startOffset, startErr := checked.Uint64FromInt64(fact.start)
	endOffset, endErr := checked.Uint64FromInt64(fact.end)
	if startErr != nil || endErr != nil {
		return selection.OccurrenceIdentity{}, errors.New("persisted token contains invalid offsets")
	}
	tokenOrdinal, tokenErr := checked.Uint32FromInt64(fact.tokenOrdinal)
	if tokenErr != nil {
		return selection.OccurrenceIdentity{}, errors.New("persisted token contains an invalid ordinal")
	}
	if fact.sentence != *currentOrdinal || len(analysis.Sentences) == 0 {
		analysis.Sentences = append(analysis.Sentences, analyzer.Sentence{})
		*sentenceOrdinals = append(*sentenceOrdinals, fact.sentence)
		*tokenOrdinals = append(*tokenOrdinals, nil)
		*currentOrdinal = fact.sentence
	}
	(*tokenOrdinals)[len(*tokenOrdinals)-1] = append((*tokenOrdinals)[len(*tokenOrdinals)-1], tokenOrdinal)
	location := analyzer.SourceLocation{SourceDocumentID: fact.unit, StartOffset: startOffset, EndOffset: endOffset}
	last := &analysis.Sentences[len(analysis.Sentences)-1]
	last.Tokens = append(last.Tokens, analyzer.Token{CanonicalLemma: fact.lemma, UPOS: fact.upos, Dependency: fact.dependency, Location: location, LexicalDiscriminator: fact.discriminator})
	return selection.OccurrenceIdentity{SourceDocumentID: fact.unit, StartOffset: startOffset, EndOffset: endOffset}, nil
}

// appendBrowseCountDecision records fact's persisted decision once per
// occurrence; a shared span keeps only its first word's decision.
func appendBrowseCountDecision(decisions []selection.OccurrenceDecision, decided map[selection.OccurrenceIdentity]bool, fact browseCountFact, occurrence selection.OccurrenceIdentity) []selection.OccurrenceDecision {
	switch {
	case fact.excluded:
		decided[occurrence] = true
		return append(decisions, selection.OccurrenceDecision{Occurrence: occurrence, Excluded: true})
	case fact.correction != nil && strings.TrimSpace(*fact.correction) != "":
		decided[occurrence] = true
		return append(decisions, selection.OccurrenceDecision{Occurrence: occurrence, Lemma: *fact.correction})
	}
	return decisions
}

// proposeBrowseCountDecisions indexes proposed decisions by occurrence.
func proposeBrowseCountDecisions(proposed []domain.LemmaReviewDecision) map[proposedOccurrence]domain.LemmaReviewDecision {
	byOccurrence := make(map[proposedOccurrence]domain.LemmaReviewDecision, len(proposed))
	for _, decision := range proposed {
		o := decision.Occurrence
		byOccurrence[proposedOccurrence{unit: o.SourceDocumentID, start: o.StartOffset, end: o.EndOffset}] = decision
	}
	return byOccurrence
}

// applyProposedBrowseDecision replaces fact's persisted decision with the
// proposed decision for the same occurrence, which previews a change without
// writing it.
func applyProposedBrowseDecision(fact *browseCountFact, proposed map[proposedOccurrence]domain.LemmaReviewDecision) {
	replacement, ok := proposed[proposedOccurrence{unit: fact.unit, start: fact.start, end: fact.end}]
	if !ok {
		return
	}
	fact.excluded, fact.correction = replacement.Excluded, nil
	if !fact.excluded && strings.TrimSpace(replacement.CanonicalLemma) != "" {
		fact.correction = &replacement.CanonicalLemma
	}
}

// browseCountValues projects each candidate to its stored count, marking an
// identity corrected when any of its occurrences carries a correction.
func browseCountValues(candidates []selection.Candidate, decisions []selection.OccurrenceDecision) map[browseCountIdentity]browseCountValue {
	corrected := make(map[selection.OccurrenceIdentity]struct{}, len(decisions))
	for _, decision := range decisions {
		if !decision.Excluded {
			corrected[decision.Occurrence] = struct{}{}
		}
	}
	result := make(map[browseCountIdentity]browseCountValue, len(candidates))
	for _, candidate := range candidates {
		result[browseCountIdentity{lemma: candidate.Identity.CanonicalLemma, upos: candidate.Identity.UPOS, discriminator: candidate.Identity.LexicalDiscriminator}] = browseCountValueForCandidate(candidate, corrected)
	}
	return result
}

// browseCountValueForCandidate reports one candidate's occurrence count and
// whether any of its sentence references carries a correction.
func browseCountValueForCandidate(candidate selection.Candidate, corrected map[selection.OccurrenceIdentity]struct{}) browseCountValue {
	value := browseCountValue{occurrences: int64(candidate.OccurrenceCount)}
	for _, ref := range candidate.SentenceReferences {
		if _, ok := corrected[selection.OccurrenceIdentity{SourceDocumentID: ref.Location.SourceDocumentID, StartOffset: ref.Location.StartOffset, EndOffset: ref.Location.EndOffset}]; ok {
			value.corrected = true
			break
		}
	}
	return value
}

// BuildVocabularyBrowseCountsTx replaces a Book's count projection for one
// completed analysis. Call it in the same transaction that publishes that
// analysis so readers never observe a pointer without matching ready counts.
func BuildVocabularyBrowseCountsTx(ctx context.Context, tx pgx.Tx, owner, book, source, run, corpus, language string) error {
	decisionRevision, err := BrowseCountDecisionRevision(ctx, tx, owner, book, run)
	if err != nil {
		return fmt.Errorf("read occurrence-decision revision for Browse counts: %w", err)
	}
	var snapshot string
	if err := tx.QueryRow(ctx, `SELECT snapshot_id::text FROM analysis_runs WHERE owner_id=$1 AND id=$2`, owner, run).Scan(&snapshot); err != nil {
		return fmt.Errorf("load analysis snapshot for Browse counts: %w", err)
	}
	scope := browseCountReadiness{owner: owner, book: book, source: source, snapshot: snapshot, run: run, corpus: corpus, language: language}
	projected, err := projectBrowseCounts(ctx, tx, scope, nil, nil)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM vocabulary_browse_counts WHERE owner_id=$1 AND book_id=$2`, owner, book); err != nil {
		return fmt.Errorf("clear previous Browse counts: %w", err)
	}
	lemmas, uposes := make([]string, 0, len(projected)), make([]string, 0, len(projected))
	discriminators := make([]string, 0, len(projected))
	counts, flags := make([]int64, 0, len(projected)), make([]bool, 0, len(projected))
	for identity, value := range projected {
		lemmas, uposes = append(lemmas, identity.lemma), append(uposes, string(identity.upos))
		discriminators = append(discriminators, identity.discriminator)
		counts, flags = append(counts, value.occurrences), append(flags, value.corrected)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count,corrected,lexical_discriminator)
SELECT $1,$2,$3,$4,$5,i.lemma,i.upos,i.occurrences,i.corrected,i.discriminator
FROM unnest($6::text[],$7::text[],$8::bigint[],$9::boolean[],$10::text[]) AS i(lemma,upos,occurrences,corrected,discriminator)`,
		owner, book, language, run, corpus, lemmas, uposes, counts, flags, discriminators); err != nil {
		return fmt.Errorf("write effective Browse counts: %w", err)
	}
	// Match occurrence decisions' per-Book advisory lock only for this short
	// publication fence, never for the evidence scan above. A decision that
	// commits during the scan changes the revision and makes this candidate
	// transaction roll back; one that starts after the fence removes readiness
	// after this transaction commits.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 193))`, owner+":"+book); err != nil {
		return fmt.Errorf("fence Browse count publication: %w", err)
	}
	currentDecisionRevision, err := BrowseCountDecisionRevision(ctx, tx, owner, book, run)
	if err != nil {
		return fmt.Errorf("verify occurrence-decision revision for Browse counts: %w", err)
	}
	if currentDecisionRevision != decisionRevision {
		return ErrBrowseCountDecisionsChanged
	}
	if _, err := tx.Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version)
VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(owner_id,book_id) DO UPDATE SET language=excluded.language,
analysis_run_id=excluded.analysis_run_id,corpus_id=excluded.corpus_id,builder_version=excluded.builder_version,ready_at=now()`,
		owner, book, language, run, corpus, VocabularyBrowseCountBuilderVersion); err != nil {
		return fmt.Errorf("publish Browse count readiness: %w", err)
	}
	return nil
}

// BrowseCountDecisionRevision fingerprints the occurrence decisions on one
// Book's analysis run. A Browse-count build publishes only if the revision is
// unchanged across its scan, and a queued rebuild is unique per revision.
func BrowseCountDecisionRevision(ctx context.Context, tx pgx.Tx, owner, book, run string) (string, error) {
	var revision string
	err := tx.QueryRow(ctx, `SELECT md5(COALESCE(jsonb_agg(jsonb_build_array(source_document_id,start_offset,end_offset,canonical_lemma,excluded)
		ORDER BY source_document_id,start_offset,end_offset)::text,'[]'))
		FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`, owner, book, run).Scan(&revision)
	return revision, err
}
