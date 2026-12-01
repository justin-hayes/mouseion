package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// exportTokensQuery reads every printed token of one run with its sentence, in
// Reading unit, sentence and token order. It is a plain pgx query because the
// export streams rows rather than holding the Book's whole analysis in memory.
const exportTokensQuery = /* #nosec G101 -- SQL text, not a credential */ `
SELECT s.unit_id, s.sentence_ordinal, s.sentence_text, s.start_offset, s.end_offset,
       t.token_ordinal, t.surface, t.raw_lemma, t.canonical_lemma, t.upos, t.morphology,
       t.dependency, t.head, COALESCE(t.head_unprinted_node, ''), t.start_offset, t.end_offset,
       COALESCE(d.canonical_lemma, ''), COALESCE(d.excluded, false)
FROM corpus_sentences s
JOIN corpus_tokens t ON t.owner_id = s.owner_id AND t.corpus_id = s.corpus_id
  AND t.analysis_run_id = s.analysis_run_id AND t.sentence_ordinal = s.sentence_ordinal
LEFT JOIN occurrence_lemma_corrections d ON d.owner_id = s.owner_id AND d.book_id = $4
  AND d.corpus_id = s.corpus_id AND d.analysis_run_id = s.analysis_run_id
  AND d.source_document_id = s.unit_id AND d.start_offset = t.start_offset AND d.end_offset = t.end_offset
WHERE s.owner_id = $1 AND s.corpus_id = $2 AND s.analysis_run_id = $3
ORDER BY s.sentence_ordinal, t.token_ordinal`

// ExportBookAnalysis streams the owner's Book's published analysis to the
// sink: the header, then each sentence with its printed tokens in Reading
// unit, sentence and token order, each with the learner's Lemma correction or
// Occurrence exclusion of that occurrence in this run. It returns domain.ErrNotFound, before the
// sink has seen anything, when the Book has no published analysis.
func (s *PostgresStore) ExportBookAnalysis(ctx context.Context, owner, bookID string, sink domain.AnalysisExportSink) error {
	header, err := sqlcgen.New(s.pool).GetPublishedAnalysisExportHeader(ctx, sqlcgen.GetPublishedAnalysisExportHeaderParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read published analysis header: %w", err)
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
	}); err != nil {
		return err
	}
	var group sentenceGroup
	for rows.Next() {
		sentence, token, err := scanExportRow(rows)
		if err != nil {
			return err
		}
		if err := group.add(sentence, token, sink); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read published analysis: %w", err)
	}
	return group.flush(sink)
}

// scanExportRow reads one joined sentence and token row.
func scanExportRow(rows pgx.Rows) (domain.AnalysisExportSentence, domain.AnalysisExportToken, error) {
	var sentence domain.AnalysisExportSentence
	var token domain.AnalysisExportToken
	var morphology []byte
	if err := rows.Scan(&sentence.UnitID, &sentence.Ordinal, &sentence.Text, &sentence.StartOffset, &sentence.EndOffset,
		&token.Ordinal, &token.Surface, &token.RawLemma, &token.CanonicalLemma, &token.UPOS, &morphology,
		&token.Dependency, &token.Head, &token.HeadUnprintedNode, &token.StartOffset, &token.EndOffset,
		&token.CorrectedLemma, &token.Excluded); err != nil {
		return sentence, token, fmt.Errorf("scan published analysis: %w", err)
	}
	if err := json.Unmarshal(morphology, &token.Morphology); err != nil {
		return sentence, token, fmt.Errorf("decode token morphology: %w", err)
	}
	return sentence, token, nil
}

// sentenceGroup collects the token rows of one sentence and hands the finished
// sentence to the sink when the next one starts.
type sentenceGroup struct {
	current domain.AnalysisExportSentence
	open    bool
}

func (g *sentenceGroup) add(sentence domain.AnalysisExportSentence, token domain.AnalysisExportToken, sink domain.AnalysisExportSink) error {
	if !g.open || g.current.UnitID != sentence.UnitID || g.current.Ordinal != sentence.Ordinal {
		if err := g.flush(sink); err != nil {
			return err
		}
		g.current, g.open = sentence, true
	}
	g.current.Tokens = append(g.current.Tokens, token)
	return nil
}

func (g *sentenceGroup) flush(sink domain.AnalysisExportSink) error {
	if !g.open {
		return nil
	}
	g.open = false
	return sink.Sentence(g.current)
}
