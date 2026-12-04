-- Study evidence (#3272, spec #3261): the language-wide facts the evidence page
-- rebuilds on every read. Nothing here is stored; each query joins the append-
-- only history to the material or context that was displayed.

-- name: ListStudyEvidenceReviews :many
-- Every graded review of the learner's words in the study language, with the
-- word's identity, the scheduling state it left and the target surface of the
-- material that displayed it. Superseded material is included: it is kept for
-- exactly this history.
SELECT p.item_kind, p.language, p.canonical_lemma, p.upos, p.lexical_discriminator,
       l.reviewed_at, l.state_after,
       COALESCE(m.target_word, '')::text AS target_word
  FROM study_review_log l
  JOIN study_progress p ON p.owner_id = l.owner_id AND p.id = l.progress_id
  LEFT JOIN study_material m ON m.owner_id = l.owner_id AND m.id = l.material_id
 WHERE l.owner_id = sqlc.arg('owner')::uuid AND p.language = sqlc.arg('language')::text
 ORDER BY l.reviewed_at, l.created_at, l.id;

-- name: ListStudyEvidenceAlreadyKnown :many
-- Every Already-known answer of the learner's words in the study language, with
-- the word's identity and the target surface of the material it answered.
SELECT e.item_kind, e.language, e.canonical_lemma, e.upos, e.lexical_discriminator,
       e.answered_at,
       COALESCE(m.target_word, '')::text AS target_word
  FROM study_already_known_event e
  LEFT JOIN study_material m ON m.owner_id = e.owner_id AND m.id = e.material_id
 WHERE e.owner_id = sqlc.arg('owner')::uuid AND e.language = sqlc.arg('language')::text
 ORDER BY e.answered_at, e.created_at, e.id;

-- name: ListStudyEvidenceFluencyForms :many
-- Every form a responded Fluency context showed the learner, with the word whose
-- context showed it and when the learner answered it. The context's written form
-- is its Form surface, falling back to its target word when the form was not
-- recorded. A form belongs to the word whose material displayed it.
SELECT COALESCE(NULLIF(c.form_surface, ''), c.target_word)::text AS surface,
       r.responded_at,
       p.item_kind::text AS item_kind,
       p.language::text AS language,
       p.canonical_lemma::text AS canonical_lemma,
       p.upos::text AS upos,
       COALESCE(p.lexical_discriminator, '')::text AS lexical_discriminator
  FROM study_fluency_response r
  JOIN study_fluency_context c ON c.owner_id = r.owner_id AND c.id = r.context_id
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE r.owner_id = sqlc.arg('owner')::uuid AND p.language = sqlc.arg('language')::text
 ORDER BY r.responded_at, r.created_at, r.id;
