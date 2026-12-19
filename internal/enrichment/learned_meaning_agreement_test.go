package enrichment

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func agreementRequest() TranslationRequest {
	return TranslationRequest{
		Language: "de", TargetLanguage: "en", CanonicalLemma: "gehen", UPOS: "VERB",
		TargetWord: "ging", ExampleSentence: "Er ging nach Hause.", LearnedMeaning: "to go",
		RequireLearnedMeaningAgreement: true,
	}
}

func agreementEnvelope(t *testing.T, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}}}})
	require.NoError(t, err)
	return body
}

func TestLearnedMeaningAgreementRequestSendsOnlyTheAssessedFields(t *testing.T) {
	body, err := passCodec(t).EncodeRequest(agreementRequest())
	require.NoError(t, err)
	var request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Messages, 2)
	assert.Equal(t, learnedMeaningAgreementSystemPrompt, request.Messages[0].Content)

	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(request.Messages[1].Content), &payload))
	var fields []string
	for field := range payload {
		fields = append(fields, field)
	}
	assert.ElementsMatch(t, LearnedMeaningAgreementPayloadFields(), fields, "the payload is exactly the reviewed field set")
	assert.JSONEq(t, `"to go"`, string(payload["learned_meaning"]))
	assert.JSONEq(t, `"f1"`, string(payload["item_id"]))
}

func TestLearnedMeaningAgreementRequestNeedsTheLearnedMeaning(t *testing.T) {
	request := agreementRequest()
	request.LearnedMeaning = " "
	_, err := passCodec(t).EncodeRequest(request)
	require.Error(t, err)
}

func TestDecodeLearnedMeaningAgreement(t *testing.T) {
	codec := passCodec(t)
	body := func(reason string) string {
		return `{"item_id":"f1","reason":"` + reason + `","gloss":"to go","sentence_translation":"He went home.","sentence_translation_targets":["went"]}`
	}
	for _, reason := range learnedMeaningReasons {
		t.Run("reason "+reason, func(t *testing.T) {
			response, _, err := codec.DecodeResponseWithUsage(agreementRequest(), agreementEnvelope(t, body(reason)))
			require.NoError(t, err)
			assert.Equal(t, reason, response.LearnedMeaningReason)
			assert.Equal(t, "to go", response.Gloss, "every reason keeps its Gloss")
			assert.Equal(t, "He went home.", response.SentenceTranslation)
			assert.Equal(t, []string{"went"}, response.SentenceTranslationTargets)
		})
	}
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{"unknown reason", body("maybe"), "reason"},
		{"missing reason", `{"item_id":"f1","gloss":"to go","sentence_translation":"x","sentence_translation_targets":[]}`, "reason"},
		{"the v1 boolean", `{"item_id":"f1","uses_learned_meaning":true,"gloss":"to go","sentence_translation":"x","sentence_translation_targets":[]}`, "unknown field"},
		{"agreeing without a gloss", `{"item_id":"f1","reason":"same-meaning","gloss":"","sentence_translation":"He went home.","sentence_translation_targets":[]}`, "needs a gloss"},
		{"disagreeing without a gloss", `{"item_id":"f1","reason":"idiomatic","gloss":"","sentence_translation":"He went home.","sentence_translation_targets":[]}`, "needs a gloss"},
		{"disagreeing without a translation", `{"item_id":"f1","reason":"idiomatic","gloss":"to go","sentence_translation":"","sentence_translation_targets":[]}`, "needs a gloss"},
		{"wrong item", `{"item_id":"c1","reason":"same-meaning","gloss":"to go","sentence_translation":"x","sentence_translation_targets":[]}`, "item_id mismatch"},
		{"unknown field", `{"item_id":"f1","reason":"same-meaning","gloss":"to go","sentence_translation":"x","sentence_translation_targets":[],"note":"y"}`, "unknown field"},
		{"duplicate field", `{"item_id":"f1","item_id":"f1","reason":"same-meaning","gloss":"to go","sentence_translation":"x","sentence_translation_targets":[]}`, "duplicate"},
		{"markup", `{"item_id":"f1","reason":"same-meaning","gloss":"<b>to go</b>","sentence_translation":"x","sentence_translation_targets":[]}`, "markup"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := codec.DecodeResponseWithUsage(agreementRequest(), agreementEnvelope(t, tc.content))
			require.ErrorIs(t, err, ErrInvalidTranslationResponse)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestLearnedMeaningAgreementRequestStatesTheAlignmentRule(t *testing.T) {
	body, err := passCodec(t).EncodeRequest(agreementRequest())
	require.NoError(t, err)
	var request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Messages, 2)

	system := request.Messages[0].Content
	for _, rule := range citationFormAlignmentRules {
		t.Run(rule, func(t *testing.T) {
			require.Contains(t, system, rule)
		})
	}
	t.Run("the empty-array instruction is kept", func(t *testing.T) {
		require.Contains(t, system, "an empty array when no reliable alignment exists")
	})
	t.Run("the old wording is replaced", func(t *testing.T) {
		require.NotContains(t, system, "identify only the target word", "the old alignment rule is replaced")
	})
	t.Run("the payload is the unchanged field set", func(t *testing.T) {
		var payload map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(request.Messages[1].Content), &payload))
		require.Len(t, payload, len(LearnedMeaningAgreementPayloadFields()))
	})
}

var learnedMeaningAgreementRecordedLanguages = []struct{ language, ticket string }{
	{"de", "#3596"},
	{"it", "#3607"},
	{"el", "#4262"},
	{"fr", "#3609"},
}

var learnedMeaningAgreementRefusedLanguages []string

func TestLearnedMeaningAgreementAssessmentRecordedLanguages(t *testing.T) {
	for _, record := range learnedMeaningAgreementRecordedLanguages {
		t.Run(record.language, func(t *testing.T) {
			assertRecordedAssessment(t, record.ticket, LearnedMeaningAgreementPayload, record.language,
				(*TranslationCodec).LearnedMeaningAgreementPromptContract, LearnedMeaningAgreementPayloadFields)

			t.Run("the superseded version is refused", func(t *testing.T) {
				superseded, ok := ProviderAssessment{}, false
				for _, assessment := range ProviderAssessments() {
					if assessment.Kind == LearnedMeaningAgreementPayload && assessment.Language == record.language {
						superseded, ok = assessment, true
						break
					}
				}
				require.True(t, ok, "a record for %s is in the compiled assessment set", record.language)
				superseded.PromptVersion = "fluency-agreement-v2"
				require.ErrorIs(t, ProviderAssessmentSet{superseded}.MaySend(LearnedMeaningAgreementPayload, record.language, passCodec(t)), ErrProviderAssessmentNotRecorded)
			})
			t.Run("the source-evidence kind is refused", func(t *testing.T) {
				require.ErrorIs(t, ProviderAssessments().MaySend(LearnedMeaningAgreementSourceEvidencePayload, record.language, passCodec(t)), ErrProviderAssessmentNotRecorded)
			})
		})
	}
	for _, language := range learnedMeaningAgreementRefusedLanguages {
		t.Run(language+" is refused", func(t *testing.T) {
			require.ErrorIs(t, ProviderAssessments().MaySend(LearnedMeaningAgreementPayload, language, passCodec(t)), ErrProviderAssessmentNotRecorded, "a language without a learned-meaning agreement assessment is not rolled out by implication")
		})
	}
}

func TestProviderAssessmentLanguagesAreDistinct(t *testing.T) {
	t.Run("Modern Greek does not cover Ancient Greek", func(t *testing.T) {
		require.ErrorIs(t, ProviderAssessments().MaySend(LearnedMeaningAgreementSourceEvidencePayload, "el", passCodec(t)), ErrProviderAssessmentNotRecorded)
	})
	t.Run("Ancient Greek does not cover Modern Greek", func(t *testing.T) {
		require.ErrorIs(t, ProviderAssessments().MaySend(LearnedMeaningAgreementPayload, "grc", passCodec(t)), ErrProviderAssessmentNotRecorded)
	})
}

func TestEnrichLearnedMeaningAgreement(t *testing.T) {
	candidate := Candidate{Language: "de", CanonicalLemma: "gehen", UPOS: "verb", TargetWord: "ging", ExampleSentence: "Er ging nach Hause."}
	t.Run("an agreeing answer keeps the occurrence's own Gloss and translation", func(t *testing.T) {
		provider := &contextualProvider{enabled: true, response: TranslationResponse{LearnedMeaningReason: LearnedMeaningReasonSameMeaning, Gloss: "to go", SentenceTranslation: "He went home.", SentenceTranslationTargets: []string{"went"}}}
		service := NewService(Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, provider)
		agreement, err := service.EnrichLearnedMeaningAgreement(context.Background(), candidate, "to go")
		require.NoError(t, err)
		assert.True(t, agreement.Agrees())
		assert.Equal(t, LearnedMeaningReasonSameMeaning, agreement.Reason)
		assert.Equal(t, "to go", agreement.Gloss)
		assert.Equal(t, []string{"went"}, agreement.SentenceTranslationTargets)
		require.Len(t, provider.requests, 1)
		assert.True(t, provider.requests[0].RequireLearnedMeaningAgreement)
		assert.Equal(t, "to go", provider.requests[0].LearnedMeaning)
		assert.Equal(t, "VERB", string(provider.requests[0].UPOS))
	})
	t.Run("a disagreement is an answer with a reason, not an error", func(t *testing.T) {
		provider := &contextualProvider{enabled: true, response: TranslationResponse{LearnedMeaningReason: LearnedMeaningReasonNotThisLemma, Gloss: "to work", SentenceTranslation: "It works.", SentenceTranslationTargets: []string{"works"}}}
		service := NewService(Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, provider)
		agreement, err := service.EnrichLearnedMeaningAgreement(context.Background(), candidate, "to go")
		require.NoError(t, err)
		assert.False(t, agreement.Agrees())
		assert.Equal(t, LearnedMeaningReasonNotThisLemma, agreement.Reason)
		assert.Equal(t, "to work", agreement.Gloss, "a disagreeing answer keeps its Gloss as evidence")
		assert.Equal(t, "It works.", agreement.SentenceTranslation)
		assert.Equal(t, []string{"works"}, agreement.SentenceTranslationTargets)
	})
	t.Run("not configured is not an answer", func(t *testing.T) {
		service := NewService(Config{ExternalEnabled: true, UserOptIn: true}, &contextualProvider{enabled: false})
		_, err := service.EnrichLearnedMeaningAgreement(context.Background(), candidate, "to go")
		require.ErrorIs(t, err, ErrExternalNotConfigured)
	})
	t.Run("a provider failure is retryable", func(t *testing.T) {
		provider := &contextualProvider{enabled: true, err: errors.New("down")}
		service := NewService(Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, provider)
		_, err := service.EnrichLearnedMeaningAgreement(context.Background(), candidate, "to go")
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrExternalNotConfigured)
	})
}

func sourceEvidenceAgreementRequest() TranslationRequest {
	request := agreementRequest()
	request.Language, request.CanonicalLemma, request.TargetWord = "grc", "λόγος", "λόγον"
	request.RequireLearnedMeaningAgreement = false
	request.RequireSourceEvidenceLearnedMeaningAgreement = true
	request.LearnedSenses = []string{"word"}
	request.ContextSenses = []string{"account", "reason"}
	return request
}

func TestSourceEvidenceLearnedMeaningAgreementRequestSendsBothSidesCitedSenses(t *testing.T) {
	body, err := passCodec(t).EncodeRequest(sourceEvidenceAgreementRequest())
	require.NoError(t, err)
	var request struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Messages, 2)
	assert.Equal(t, learnedMeaningAgreementSourceEvidenceSystemPrompt, request.Messages[0].Content)

	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(request.Messages[1].Content), &payload))
	var fields []string
	for field := range payload {
		fields = append(fields, field)
	}
	assert.ElementsMatch(t, LearnedMeaningAgreementSourceEvidencePayloadFields(), fields, "the payload is exactly the variant's field set")
	assert.JSONEq(t, `["word"]`, string(payload["learned_senses"]))
	assert.JSONEq(t, `["account","reason"]`, string(payload["context_senses"]))
	assert.NotContains(t, request.Messages[1].Content, "sense_id", "no dictionary sense ID is transmitted")
	assert.NotContains(t, request.Messages[0].Content, "sense_id")
	assert.JSONEq(t, `"to go"`, string(payload["learned_meaning"]))
}

func TestSourceEvidenceLearnedMeaningAgreementRequestNeedsTheOccurrencesSenses(t *testing.T) {
	request := sourceEvidenceAgreementRequest()
	request.ContextSenses = nil
	_, err := passCodec(t).EncodeRequest(request)
	require.Error(t, err)
}

func TestSourceEvidenceLearnedMeaningAgreementRequestSendsAnEmptyLearnedSideAsAnEmptyArray(t *testing.T) {
	request := sourceEvidenceAgreementRequest()
	request.LearnedSenses = nil
	body, err := passCodec(t).EncodeRequest(request)
	require.NoError(t, err)
	assert.Contains(t, string(body), `\"learned_senses\":[]`)
}

func TestSourceEvidenceLearnedMeaningAgreementRequestStatesTheAlignmentRule(t *testing.T) {
	body, err := passCodec(t).EncodeRequest(sourceEvidenceAgreementRequest())
	require.NoError(t, err)
	var request struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Messages, 2)

	system := request.Messages[0].Content
	for _, rule := range citationFormAlignmentRules {
		t.Run(rule, func(t *testing.T) {
			require.Contains(t, system, rule)
		})
	}
	t.Run("the discontinuity and empty-array instruction is kept", func(t *testing.T) {
		require.Contains(t, system, "use one excerpt for a contiguous phrase, multiple excerpts only for a confident discontinuous correspondence, and an empty array when no reliable alignment exists")
	})
	t.Run("the shared prompt names a Greek function word", func(t *testing.T) {
		require.Contains(t, system, `"with" for ἔχων`)
	})
	t.Run("the old wording is replaced", func(t *testing.T) {
		require.NotContains(t, system, "identify only the target word", "the old alignment rule is replaced")
	})
	t.Run("the payload is the variant's unchanged ten-field set", func(t *testing.T) {
		var payload map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(request.Messages[1].Content), &payload))
		require.Len(t, payload, len(LearnedMeaningAgreementSourceEvidencePayloadFields()))
	})
}

func TestModernLearnedMeaningAgreementContractIsNotTheVariants(t *testing.T) {
	assert.Equal(t, "fluency-agreement-v3", passCodec(t).LearnedMeaningAgreementPromptContract())
	assert.Equal(t, []string{"item_id", "language", "target_language", "canonical_lemma", "upos", "target_word", "example_sentence", "learned_meaning"}, LearnedMeaningAgreementPayloadFields())
	assert.NotEqual(t, passCodec(t).LearnedMeaningAgreementPromptContract(), passCodec(t).LearnedMeaningAgreementSourceEvidencePromptContract())
}

func TestSourceEvidenceLearnedMeaningAgreementDecodesLikeTheModernAnswer(t *testing.T) {
	body := agreementEnvelope(t, `{"item_id":"f1","reason":"different-meaning","gloss":"account","sentence_translation":"An account.","sentence_translation_targets":["account"]}`)
	response, err := passCodec(t).DecodeResponse(sourceEvidenceAgreementRequest(), body)
	require.NoError(t, err)
	assert.Equal(t, LearnedMeaningReasonDifferentMeaning, response.LearnedMeaningReason)
}

func TestSourceEvidenceLearnedMeaningAgreementAssessmentsAreRecordedForGreekAndLatinOnly(t *testing.T) {
	for _, record := range []struct{ ticket, language string }{{"#3597", "grc"}, {"#3597", "la"}} {
		t.Run(record.language+" is recorded", func(t *testing.T) {
			assertRecordedAssessment(t, record.ticket, LearnedMeaningAgreementSourceEvidencePayload, record.language,
				(*TranslationCodec).LearnedMeaningAgreementSourceEvidencePromptContract, LearnedMeaningAgreementSourceEvidencePayloadFields)
		})
	}
	t.Run("the Latin disposition is the Study surface", func(t *testing.T) {
		require.Equal(t, "approved for personal use of the locally produced Study surface", learnedMeaningAgreementSourceEvidenceLatinAssessment.Disposition)
	})
	t.Run("de is refused", func(t *testing.T) {
		require.ErrorIs(t, ProviderAssessments().MaySend(LearnedMeaningAgreementSourceEvidencePayload, "de", passCodec(t)), ErrProviderAssessmentNotRecorded)
	})
	t.Run("the superseded versions are refused", func(t *testing.T) {
		greek, latin := learnedMeaningAgreementSourceEvidenceGreekAssessment, learnedMeaningAgreementSourceEvidenceLatinAssessment
		greek.PromptVersion, latin.PromptVersion = "fluency-agreement-source-evidence-v2", "fluency-agreement-source-evidence-v2"
		t.Run("grc is refused", func(t *testing.T) {
			require.ErrorIs(t, ProviderAssessmentSet{greek}.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "grc", passCodec(t)), ErrProviderAssessmentNotRecorded)
		})
		t.Run("la is refused", func(t *testing.T) {
			require.ErrorIs(t, ProviderAssessmentSet{latin}.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "la", passCodec(t)), ErrProviderAssessmentNotRecorded)
		})
	})
	t.Run("each record answers only for its own language", func(t *testing.T) {
		t.Run("the Greek record refuses Latin", func(t *testing.T) {
			require.ErrorIs(t, ProviderAssessmentSet{learnedMeaningAgreementSourceEvidenceGreekAssessment}.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "la", passCodec(t)), ErrProviderAssessmentNotRecorded)
		})
		t.Run("the Latin record refuses Greek", func(t *testing.T) {
			require.ErrorIs(t, ProviderAssessmentSet{learnedMeaningAgreementSourceEvidenceLatinAssessment}.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "grc", passCodec(t)), ErrProviderAssessmentNotRecorded)
		})
	})
	t.Run("the Greek record is re-recorded", func(t *testing.T) {
		require.Equal(t, "fluency-agreement-source-evidence-v3", learnedMeaningAgreementSourceEvidenceGreekAssessment.PromptVersion)
		require.Equal(t, "grc", learnedMeaningAgreementSourceEvidenceGreekAssessment.Language)
	})
	t.Run("the Latin record is re-recorded", func(t *testing.T) {
		require.Equal(t, "fluency-agreement-source-evidence-v3", learnedMeaningAgreementSourceEvidenceLatinAssessment.PromptVersion)
		require.Equal(t, "la", learnedMeaningAgreementSourceEvidenceLatinAssessment.Language)
	})
	t.Run("the German record is re-recorded", func(t *testing.T) {
		require.Equal(t, "de", learnedMeaningAgreementAssessment.Language)
		require.Equal(t, "fluency-agreement-v3", learnedMeaningAgreementAssessment.PromptVersion)
	})
}

func TestSourceEvidenceLearnedMeaningAgreementGateAcceptsATestRecordedAssessment(t *testing.T) {
	recorded := ProviderAssessmentSet{{
		Kind: LearnedMeaningAgreementSourceEvidencePayload, Language: "grc", Provider: passCodec(t).ProviderName(),
		PromptVersion: passCodec(t).LearnedMeaningAgreementSourceEvidencePromptContract(), Fields: LearnedMeaningAgreementSourceEvidencePayloadFields(),
		Ticket: "test", Recorded: true,
	}}
	require.NoError(t, recorded.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "grc", passCodec(t)), "a test-recorded assessment opens the gate")
	require.ErrorIs(t, recorded.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "la", passCodec(t)), ErrProviderAssessmentNotRecorded, "for its own language alone")
	require.ErrorIs(t, recorded.MaySend(LearnedMeaningAgreementPayload, "grc", passCodec(t)), ErrProviderAssessmentNotRecorded, "the modern kind is not covered by the variant's record")
	drifted := recorded
	drifted[0].Fields = append([]string{"x"}, drifted[0].Fields...)
	require.ErrorIs(t, drifted.MaySend(LearnedMeaningAgreementSourceEvidencePayload, "grc", passCodec(t)), ErrProviderAssessmentNotRecorded)
}

func TestEnrichSourceEvidenceLearnedMeaningAgreement(t *testing.T) {
	candidate := Candidate{Language: "grc", CanonicalLemma: "λόγος", UPOS: "noun", TargetWord: "λόγον", ExampleSentence: "ὁρᾷ τὸν λόγον."}
	learned, occurrence := []string{"word"}, []string{"account"}
	provider := &contextualProvider{enabled: true, response: TranslationResponse{LearnedMeaningReason: LearnedMeaningReasonSameMeaning, Gloss: "word", SentenceTranslation: "He sees the word.", SentenceTranslationTargets: []string{"word"}}}
	service := NewService(Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, provider)
	agreement, err := service.EnrichSourceEvidenceLearnedMeaningAgreement(context.Background(), candidate, "word", learned, occurrence)
	require.NoError(t, err)
	assert.True(t, agreement.Agrees())
	require.Len(t, provider.requests, 1)
	assert.True(t, provider.requests[0].RequireSourceEvidenceLearnedMeaningAgreement)
	assert.False(t, provider.requests[0].RequireLearnedMeaningAgreement)
	assert.Equal(t, learned, provider.requests[0].LearnedSenses)
	assert.Equal(t, occurrence, provider.requests[0].ContextSenses)

	notConfigured := NewService(Config{ExternalEnabled: true, UserOptIn: true}, &contextualProvider{enabled: false})
	_, err = notConfigured.EnrichSourceEvidenceLearnedMeaningAgreement(context.Background(), candidate, "word", learned, occurrence)
	require.ErrorIs(t, err, ErrExternalNotConfigured)
}
