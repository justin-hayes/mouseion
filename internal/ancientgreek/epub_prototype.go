package ancientgreek

// PROTOTYPE, throwaway: wayfinder ticket "Prototype three classical EPUBs and
// read them on KOReader". Not the generator. Never merge.

import "github.com/justin-hayes/mouseion/internal/domain"

// ProtoToken is one printed token with its rune span in the sentence text and
// its own citation.
type ProtoToken struct {
	Start, End int
	Citation   string
}

// ProtoSentence is one sentence of the cut, in published order.
type ProtoSentence struct {
	Text         string
	Tokens       []ProtoToken
	SpeakerLabel bool
}

// PrototypeCut cuts the unit through CutUnit, then walks the same sentences
// again to recover each printed token's citation. It checks that the texts
// agree with the published sentences.
func (p *ParsedWork) PrototypeCut(definition domain.ReadingUnitDefinition) ([]ProtoSentence, error) {
	unit, err := p.CutUnit(definition)
	if err != nil {
		return nil, err
	}
	start, _ := parseCitation(definition.CitationStart)
	end, _ := parseCitation(definition.CitationEnd)
	dialect := dialectFor(p.doc.latin)
	var out []ProtoSentence
	for _, sentence := range p.doc.sentences {
		if len(sentence.tokens) == 0 {
			continue
		}
		located, _, err := sentenceLocation(sentence, start, end)
		if err != nil {
			return nil, err
		}
		if located == locationOutside {
			continue
		}
		rec := reconstructFor(sentence, dialect)
		ps := ProtoSentence{Text: rec.text, SpeakerLabel: isSpeakerLabel(sentence)}
		for i, token := range rec.kept {
			ps.Tokens = append(ps.Tokens, ProtoToken{Start: rec.spans[i][0], End: rec.spans[i][1], Citation: token.citation})
		}
		out = append(out, ps)
	}
	if len(out) != len(unit.Result.Sentences) {
		return nil, &ImportError{Code: CodeUnknownInterpret, Detail: "prototype: sentence count differs from the cut"}
	}
	for i := range out {
		if out[i].Text != unit.Result.Sentences[i].Text {
			return nil, &ImportError{Code: CodeUnknownInterpret, Detail: "prototype: sentence text differs from the cut"}
		}
	}
	return out, nil
}
