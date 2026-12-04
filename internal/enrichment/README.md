# External LLM translation

Mouseion supports OpenAI-compatible Chat Completions endpoints through
`NewConfiguredLLMProvider`.
The administrator controls the shared provider with:

- `MOUSEION_LLM_ENABLED`: set to `true` to enable external translation.
- `MOUSEION_LLM_API_KEY`: bearer credential (required when enabled).
- `MOUSEION_LLM_MODEL`: backend model name (required when enabled).
- `MOUSEION_LLM_BASE_URL`: optional API root; defaults to
  `https://api.openai.com/v1` and can point to a self-hosted compatible server.
- `MOUSEION_LLM_TIMEOUT`: optional positive Go duration; defaults to `30s`.
- `MOUSEION_LLM_REASONING_EFFORT`: optional `low`, `medium`, or `high` value;
  defaults to `low`.
- `MOUSEION_LLM_IDIOM_REASONING_EFFORT`: optional `low`, `medium`, or `high`
  value for idiom-card requests only; unset uses
  `MOUSEION_LLM_REASONING_EFFORT`.
- `MOUSEION_LLM_SUPPORTS_REASONING_EFFORT`: optional boolean for a custom
  endpoint/model that supports the OpenAI `reasoning_effort` request field.

Admin enablement is not user consent. Pass the user's current preference as
`EnrichmentConfig.UserOptIn`; external calls occur only when that flag and
`ExternalEnabled` are both true. Use `SentenceContext` to send the canonical
lemma, tested surface form, and one example sentence, or `LemmaOnly` to omit the
sentence and tested surface entirely.

Mouseion sends `reasoning_effort` only for recognized OpenAI reasoning models at
`api.openai.com`, or when `MOUSEION_LLM_SUPPORTS_REASONING_EFFORT=true` is set.
Unknown and self-hosted endpoints therefore retain the compatible request shape
unless explicitly opted in. Reasoning requests omit `temperature`, which some
reasoning models reject; other requests continue to send `temperature: 0`.
The prompt requests one concise, strict JSON object and does not use a universal
verbosity field.

The provider request carries the language pair, canonical lemma, UPOS, and any
dictionary candidate senses. Under `SentenceContext` it also carries the tested
surface form and the complete example sentence; `LemmaOnly` omits both. Passage
context and idiom-card fields are sent only by the contracts that need them. A
response may include a complete sentence translation and
`sentence_translation_targets`, an ordered array of plain-text excerpts that
identify the target within that translation. Results use
the immutable external cache; cache keys include the complete source sentence
hash, language, provider, and model/prompt version, and result provenance
records that version and the cache timestamp. Provider HTML is never trusted.
HTTP 408, 429, and 5xx responses are retryable by the enrichment service;
failures become warnings in the inline pipeline, while durable jobs may retry
them through River.
