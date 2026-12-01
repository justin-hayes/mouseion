package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// exportTokensQuery reads every printed token of one run with its sentence, in
// unit, sentence and token order. A Multiword token and a Named entity ride on
// the row of their first word, so the query streams them with the words instead
// of loading every token or span of the run first. The join leaves out a
// sentence with no printed tokens: it has no word line, so a block for it would
// not be valid CoNLL-U. It is a plain pgx query because the export streams rows
// rather than holding the Book's whole analysis in memory.
const exportTokensQuery = /* #nosec G101 -- SQL text, not a credential */ `
SELECT s.unit_id, s.sentence_ordinal, s.sentence_text, s.start_offset, s.end_offset,
       t.token_ordinal, t.surface, t.raw_lemma, t.canonical_lemma, t.upos, COALESCE(t.native_tag, ''), t.morphology,
       t.dependency, t.head, COALESCE(t.head_unprinted_node, ''), t.start_offset, t.end_offset,
       t.headword, t.lexical_discriminator,
       COALESCE(d.canonical_lemma, ''), COALESCE(d.excluded, false),
       COALESCE(m.first_word_ordinal, -1)::bigint, COALESCE(m.last_word_ordinal, -1)::bigint,
       COALESCE(m.written_form, ''), COALESCE(m.start_offset, 0)::bigint, COALESCE(m.end_offset, 0)::bigint,
       COALESCE(e.last_word_ordinal, -1)::bigint, COALESCE(e.type, '')
FROM corpus_sentences s
JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.corpus_id = s.corpus_id
  AND t.analysis_run_id = s.analysis_run_id AND t.sentence_ordinal = s.sentence_ordinal
LEFT JOIN corpus_multiword_tokens m ON m.owner_id = s.owner_id AND m.corpus_id = s.corpus_id
  AND m.analysis_run_id = s.analysis_run_id AND m.sentence_ordinal = s.sentence_ordinal
  AND m.first_word_ordinal = t.token_ordinal
LEFT JOIN corpus_named_entities e ON e.owner_id = s.owner_id AND e.corpus_id = s.corpus_id
  AND e.analysis_run_id = s.analysis_run_id AND e.sentence_ordinal = s.sentence_ordinal
  AND e.first_word_ordinal = t.token_ordinal
LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = s.owner_id AND d.book_id = $4
  AND d.corpus_id = s.corpus_id AND d.analysis_run_id = s.analysis_run_id
  AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
WHERE s.owner_id = $1 AND s.corpus_id = $2 AND s.analysis_run_id = $3
ORDER BY s.sentence_ordinal, t.token_ordinal`

// ExportBookAnalysis streams the owner's Book's published analysis to the
// sink: the header, then each sentence with its printed tokens in readable
// unit, sentence and token order, each with the learner's Lemma correction or
// Occurrence exclusion of that occurrence in this run. Before the sink has
// seen anything it returns domain.ErrNotFound when the Book has no published
// analysis, and domain.ErrAnalysisExportEmpty when the analysis has no tokens.
func (s *PostgresStore) ExportBookAnalysis(ctx context.Context, owner, bookID string, sink domain.AnalysisExportSink) error {
	header, err := sqlcgen.New(s.pool).GetPublishedAnalysisExportHeader(ctx, sqlcgen.GetPublishedAnalysisExportHeaderParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read published analysis header: %w", err)
	}
	// The unprinted nodes are read before the token cursor opens: a second
	// query while the cursor holds its connection could exhaust the pool.
	nodes, err := s.exportUnprintedNodes(ctx, owner, header.AnalysisRunID)
	if err != nil {
		return err
	}
	rows, err := s.pool.Query(ctx, exportTokensQuery, owner, header.CorpusID, header.AnalysisRunID, bookID)
	if err != nil {
		return fmt.Errorf("stream published analysis: %w", err)
	}
	defer rows.Close()
	if err := sink.Header(domain.AnalysisExportHeader{
		Language: header.Language, AnalyzerName: header.AnalyzerName, AnalyzerVersion: header.AnalyzerVersion,
		ConfigIdentity: header.ConfigIdentity, NormalizationProfile: header.NormalizationProfile,
		NormalizationVersion: header.NormalizationVersion, SyntaxState: header.SyntaxState,
		NativeTagScheme: header.NativeTagScheme,
	}); err != nil {
		return err
	}
	group := sentenceGroup{nodes: nodes}
	for rows.Next() {
		row, err := scanExportRow(rows)
		if err != nil {
			return err
		}
		if err := group.add(row, sink); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read published analysis: %w", err)
	}
	if err := group.flush(sink); err != nil {
		return err
	}
	if group.written == 0 {
		return domain.ErrAnalysisExportEmpty
	}
	return nil
}

// exportRow is one joined sentence and token row, with the Multiword token and
// the Named entity whose first word it is, when it has either. An entity
// appears on its first word's row, so the token stream carries every span
// without a second query.
type exportRow struct {
	sentence          domain.AnalysisExportSentence
	token             domain.AnalysisExportToken
	multiwordToken    domain.AnalysisExportMultiwordToken
	hasMultiwordToken bool
	entity            domain.AnalysisExportNamedEntity
	hasEntity         bool
}

// scanExportRow reads one joined sentence and token row.
func scanExportRow(rows pgx.Rows) (exportRow, error) {
	var row exportRow
	var morphology []byte
	var entityType string
	if err := rows.Scan(&row.sentence.UnitID, &row.sentence.Ordinal, &row.sentence.Text, &row.sentence.StartOffset, &row.sentence.EndOffset,
		&row.token.Ordinal, &row.token.Surface, &row.token.RawLemma, &row.token.CanonicalLemma, &row.token.UPOS, &row.token.NativeTag, &morphology,
		&row.token.Dependency, &row.token.Head, &row.token.HeadUnprintedNode, &row.token.StartOffset, &row.token.EndOffset,
		&row.token.Headword, &row.token.LexicalDiscriminator,
		&row.token.CorrectedLemma, &row.token.Excluded,
		&row.multiwordToken.FirstWord, &row.multiwordToken.LastWord, &row.multiwordToken.WrittenForm,
		&row.multiwordToken.StartOffset, &row.multiwordToken.EndOffset,
		&row.entity.LastWord, &entityType); err != nil {
		return exportRow{}, fmt.Errorf("scan published analysis: %w", err)
	}
	if err := json.Unmarshal(morphology, &row.token.Morphology); err != nil {
		return exportRow{}, fmt.Errorf("decode token morphology: %w", err)
	}
	row.hasMultiwordToken = row.multiwordToken.FirstWord >= 0
	row.hasEntity = row.entity.LastWord >= 0
	row.entity.FirstWord, row.entity.Type = row.token.Ordinal, domain.AnalysisExportNamedEntityType(entityType)
	return row, nil
}

// exportUnprintedNodes reads the run's unprinted syntax nodes by sentence
// ordinal, each sentence's nodes in source order. Only an elliptical sentence
// of a native_agdt run has any, so the set is small beside the tokens.
func (s *PostgresStore) exportUnprintedNodes(ctx context.Context, owner, runID string) (map[int64][]domain.AnalysisExportNode, error) {
	rows, err := sqlcgen.New(s.pool).ListConstructionUnprintedNodes(ctx, sqlcgen.ListConstructionUnprintedNodesParams{Owner: owner, AnalysisRun: runID})
	if err != nil {
		return nil, fmt.Errorf("read unprinted syntax nodes: %w", err)
	}
	nodes := map[int64][]domain.AnalysisExportNode{}
	for _, row := range rows {
		node := domain.AnalysisExportNode{SourceID: row.SourceID, Dependency: row.Dependency, HeadNode: row.HeadUnprintedNode}
		if row.HeadTokenOrdinal.Valid {
			ordinal := row.HeadTokenOrdinal.Int64
			node.HeadToken = &ordinal
		}
		nodes[row.SentenceOrdinal] = append(nodes[row.SentenceOrdinal], node)
	}
	for _, sentence := range nodes {
		sort.SliceStable(sentence, func(i, j int) bool { return sourceIDBefore(sentence[i].SourceID, sentence[j].SourceID) })
	}
	return nodes, nil
}

// sourceIDBefore orders source IDs numerically, so 10 follows 9; an ID that is
// not a number follows every number.
func sourceIDBefore(a, b string) bool {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return x < y
	case errA == nil:
		return true
	case errB == nil:
		return false
	}
	return a < b
}

// sentenceGroup collects the token rows of one sentence and hands the finished
// sentence to the sink when the next one starts.
type sentenceGroup struct {
	current domain.AnalysisExportSentence
	open    bool
	written int
	nodes   map[int64][]domain.AnalysisExportNode
}

func (g *sentenceGroup) add(row exportRow, sink domain.AnalysisExportSink) error {
	if !g.open || g.current.UnitID != row.sentence.UnitID || g.current.Ordinal != row.sentence.Ordinal {
		if err := g.flush(sink); err != nil {
			return err
		}
		g.current, g.open = row.sentence, true
		g.current.UnprintedNodes = g.nodes[row.sentence.Ordinal]
	}
	if row.hasMultiwordToken {
		g.current.MultiwordTokens = append(g.current.MultiwordTokens, row.multiwordToken)
	}
	if row.hasEntity {
		g.current.NamedEntities = append(g.current.NamedEntities, row.entity)
	}
	g.current.Tokens = append(g.current.Tokens, row.token)
	return nil
}

func (g *sentenceGroup) flush(sink domain.AnalysisExportSink) error {
	if !g.open {
		return nil
	}
	g.open = false
	g.written++
	return sink.Sentence(g.current)
}
