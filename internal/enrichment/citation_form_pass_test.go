package enrichment

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	greekCitationFormVersion = "translation-v20-evidence-assisted-greek-entries-citation-form"
	latinCitationFormVersion = "translation-v21-evidence-assisted-latin-citation-form"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// citationFormGlossRules are the Gloss rules of the modern contextual-Gloss
// contract that the Greek stacked-homograph and Latin pass contracts adopt
// (#2779): the lemma's meaning in citation form, never the sentence's
// inflection, number or arguments, one to three words.
var citationFormGlossRules = []string{
	"Gloss is the English equivalent of the supplied lemma in the sense the representative sentence uses, in citation form: verbs as \"to …\", nouns singular without an article, adjectives in base form.",
	`never carry the sentence's inflection, number or arguments`,
	`Keep the Gloss to one to three words; close comma-separated synonyms are allowed only when one word would mislead.`,
}

// citationFormAlignmentRules are the tightened alignment rule: the highlight
// covers only the English words that render the target itself.
var citationFormAlignmentRules = []string{
	`only the English words that render the target itself, never its subject, object, complements or modifiers`,
	`Where the English renders the target with a function word`,
	`only that word`,
}

func TestCitationFormPassPromptVersionsArePinned(t *testing.T) {
	assert.Equal(t, greekCitationFormVersion, greekEntryEvidenceAssistedPassPromptVersion)
	assert.Equal(t, latinCitationFormVersion, latinEvidenceAssistedPassPromptVersion)
	codec := passCodec(t)
	assert.Equal(t, greekCitationFormVersion, codec.GreekEntryEvidenceAssistedPassPromptContract())
	assert.Equal(t, latinCitationFormVersion, codec.LatinEvidenceAssistedPassPromptContract())
	assert.Equal(t, "gpt-test/"+greekCitationFormVersion, codec.GreekEntryEvidenceAssistedPassProviderVersion())
	assert.Equal(t, "gpt-test/"+latinCitationFormVersion, codec.LatinEvidenceAssistedPassProviderVersion())
}

func TestCitationFormPassPromptsStateTheGlossAndAlignmentRules(t *testing.T) {
	prompts := map[string]string{
		"Greek": greekEntryEvidenceAssistedPassSystemPrompt,
		"Latin": latinEvidenceAssistedPassSystemPrompt,
	}
	for name, prompt := range prompts {
		t.Run(name, func(t *testing.T) {
			for _, rule := range append(append([]string{}, citationFormGlossRules...), citationFormAlignmentRules...) {
				assert.Contains(t, prompt, rule)
			}
			assert.NotContains(t, prompt, "gloss must be one brief English cue", "the old Gloss rule is replaced")
			assert.NotContains(t, prompt, "identify only the smallest meaning-bearing words or phrases corresponding to the supplied target", "the old alignment rule is replaced")
		})
	}
	assert.Contains(t, greekEntryEvidenceAssistedPassSystemPrompt, "ἔχων", "Greek's example names a Greek function-word rendering")
}

// TestCitationFormPassFieldSetsAreUnchanged proves the new versions change the
// prompt only, never the payload.
func TestCitationFormPassFieldSetsAreUnchanged(t *testing.T) {
	want := []string{"item_id", "language", "target_language", "canonical_lemma", "upos", "target_word", "example_sentence", "passage_context", "candidate_senses"}
	assert.Equal(t, want, GreekEntryEvidenceAssistedPassPayloadFields())
	assert.Equal(t, want, LatinEvidenceAssistedPassPayloadFields())
}

// TestCitationFormPassContractsAreRecordedExactly proves the compiled
// assessments (#2781) allow exactly the new prompt versions for Greek and Latin
// and refuse the superseded ones.
func TestCitationFormPassContractsAreRecordedExactly(t *testing.T) {
	codec := passCodec(t)
	require.NoError(t, ProviderAssessments().MaySend(GreekEntryEvidenceAssistedPassPayload, "grc", codec))
	require.NoError(t, ProviderAssessments().MaySend(LatinEvidenceAssistedPassPayload, "la", codec))
	assert.Equal(t, greekCitationFormVersion, greekEntryEvidenceAssistedPassAssessment.PromptVersion)
	assert.Equal(t, latinCitationFormVersion, latinEvidenceAssistedPassAssessment.PromptVersion)
	assert.Equal(t, "#2781", greekEntryEvidenceAssistedPassAssessment.Ticket)
	assert.Equal(t, "#2781", latinEvidenceAssistedPassAssessment.Ticket)

	t.Run("the superseded versions are refused", func(t *testing.T) {
		greek, latin := greekEntryEvidenceAssistedPassAssessment, latinEvidenceAssistedPassAssessment
		greek.PromptVersion, latin.PromptVersion = "translation-v19-evidence-assisted-greek-entries", "translation-v18-evidence-assisted-latin"
		require.ErrorIs(t, ProviderAssessmentSet{greek}.MaySend(GreekEntryEvidenceAssistedPassPayload, "grc", codec), ErrProviderAssessmentNotRecorded)
		require.ErrorIs(t, ProviderAssessmentSet{latin}.MaySend(LatinEvidenceAssistedPassPayload, "la", codec), ErrProviderAssessmentNotRecorded)
	})
	t.Run("the records answer only for their own language", func(t *testing.T) {
		require.ErrorIs(t, ProviderAssessments().MaySend(GreekEntryEvidenceAssistedPassPayload, "la", codec), ErrProviderAssessmentNotRecorded)
		require.ErrorIs(t, ProviderAssessments().MaySend(LatinEvidenceAssistedPassPayload, "grc", codec), ErrProviderAssessmentNotRecorded)
	})
}

// TestModernContractSharesTheAlignmentRule proves the modern contextual-Gloss
// contract carries the same tightened alignment rule as the Greek and Latin
// passes (#3583, ADR 0174).
func TestModernContractSharesTheAlignmentRule(t *testing.T) {
	for _, rule := range citationFormAlignmentRules {
		t.Run(rule, func(t *testing.T) {
			require.Contains(t, contextualGlossSystemPrompt, rule)
		})
	}
}

// TestGermanAgreementSharesTheAlignmentRule proves the learned-meaning
// agreement contract, which prepares German Review contexts, carries the same
// tightened alignment rule as the modern contextual-Gloss contract (#3596, ADR
// 0176).
func TestGermanAgreementSharesTheAlignmentRule(t *testing.T) {
	for _, rule := range citationFormAlignmentRules {
		t.Run(rule, func(t *testing.T) {
			require.Contains(t, learnedMeaningAgreementSystemPrompt, rule)
		})
	}
	t.Run("the old wording is replaced", func(t *testing.T) {
		require.NotContains(t, learnedMeaningAgreementSystemPrompt, "identify only the target word")
	})
	t.Run("the empty-array instruction is kept", func(t *testing.T) {
		require.Contains(t, learnedMeaningAgreementSystemPrompt, "an empty array when no reliable alignment exists")
	})
}

// TestSourceEvidenceAgreementSharesTheAlignmentRule proves the source-evidence
// learned-meaning agreement contract, which prepares Ancient Greek and Latin
// Review contexts, carries the same tightened alignment rule as the modern
// contextual-Gloss contract (#3597, ADR 0176).
func TestSourceEvidenceAgreementSharesTheAlignmentRule(t *testing.T) {
	for _, rule := range citationFormAlignmentRules {
		t.Run(rule, func(t *testing.T) {
			require.Contains(t, learnedMeaningAgreementSourceEvidenceSystemPrompt, rule)
		})
	}
	t.Run("the old wording is replaced", func(t *testing.T) {
		require.NotContains(t, learnedMeaningAgreementSourceEvidenceSystemPrompt, "identify only the target word")
	})
	t.Run("the empty-array instruction is kept", func(t *testing.T) {
		require.Contains(t, learnedMeaningAgreementSourceEvidenceSystemPrompt, "an empty array when no reliable alignment exists")
	})
}

// TestModernAndAgreementContractsArePinnedByteForByte pins the modern
// contextual-Gloss contract, German's learned-meaning agreement contract and its
// source-evidence variant by the SHA-256 of their system prompts and their
// prompt versions, so none changes without a new prompt version. The modern
// contract's pin is the v22 prompt that adopted the alignment rule (#3583).
func TestModernAndAgreementContractsArePinnedByteForByte(t *testing.T) {
	tests := []struct {
		name, prompt, hash string
	}{
		{"modern contextual Gloss", contextualGlossSystemPrompt, "97313b7c0e7b2c097f7156b2a98533240f506fe444705a64f3fa4e7c71c7ca8f"},
		{"learned-meaning agreement", learnedMeaningAgreementSystemPrompt, "d04316ab724955c81ffea9e8182eb4f7026629496e6fd837b33eff20ed2fb95a"},
		{"learned-meaning agreement, source evidence", learnedMeaningAgreementSourceEvidenceSystemPrompt, "af021ed84e2fab41856c1a7c8f448b8a506d84b77286c14a976937cd3f5d1a62"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.hash, sha256Hex(tc.prompt))
		})
	}
	versions := []struct{ name, got, want string }{
		{"modern contextual Gloss version", contextualGlossPromptVersion, "translation-v22-target-only-alignment"},
		{"learned-meaning agreement version", learnedMeaningAgreementPromptVersion, "fluency-agreement-v3"},
		{"learned-meaning agreement, source evidence version", learnedMeaningAgreementSourceEvidencePromptVersion, "fluency-agreement-source-evidence-v3"},
	}
	for _, tc := range versions {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.got)
		})
	}
}

// TestCheckPassAssessmentAllowsFrozenWorkUnderTheRecordedContracts proves the
// last check before a pass is encoded allows Latin and Greek work under the
// recorded contracts, and that the client no longer refuses on the assessment.
func TestCheckPassAssessmentAllowsFrozenWorkUnderTheRecordedContracts(t *testing.T) {
	codec := passCodec(t)
	latin := latinPassRequest()
	latin.RequireEvidenceAssistedPass = true
	greekStudy := greekEntryPassRequest()
	greekStudy.RequireEvidenceAssistedPass = true

	require.NoError(t, CheckPassAssessment(codec, latin))
	require.NoError(t, CheckPassAssessment(codec, greekStudy))
	require.NoError(t, CheckPassAssessment(codec, TranslationRequest{Language: "la"}), "a request that is not a pass is never refused")
}
