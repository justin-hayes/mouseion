package epub

import (
	"errors"
	"strconv"
	"strings"
)

// Main text decisions a Push check reports (ADR 0205 §1).
const (
	MainTextDecisionDeclared   = "declared"
	MainTextDecisionRecognised = "recognised"
	MainTextDecisionNone       = "none"
)

// Main text sources a Push check reports.
const (
	MainTextSourceLandmarks        = "landmarks"
	MainTextSourceDistributor      = "distributor"
	MainTextSourceMarkupConvention = "markup_convention"
	MainTextSourceWholeSnapshot    = "whole_snapshot"
)

// Reasons a Push check reports when the decision is none.
const (
	UndeclaredReasonAmbiguousBodyMatter = "ambiguous_bodymatter"
	UndeclaredReasonMainTextEmpty       = "main_text_empty"
	UndeclaredReasonEPUB2GuideDeclares  = "epub2_guide_declares"
	UndeclaredReasonEPUB2               = "epub2"
	UndeclaredReasonNoBodyMatter        = "no_bodymatter"
	UndeclaredReasonNotExtractable      = "not_extractable"
)

// guideDeclaredMainTextTypes are the EPUB 2 guide reference types that declare
// main text or back matter, the types Calibre's Upgrade book internals maps to
// EPUB 3 landmarks.
var guideDeclaredMainTextTypes = map[string]struct{}{
	"text":             {},
	"bibliography":     {},
	"index":            {},
	"glossary":         {},
	"colophon":         {},
	"other.backmatter": {},
}

// PushCheckUnit is one readable unit of the file in extraction order.
type PushCheckUnit struct {
	Title      string `json:"title"`
	Characters int    `json:"characters"`
	MainText   bool   `json:"main_text"`
}

// PushCheck is the write-free report of what a Push would decide for one EPUB
// (ADR 0205 §7): whether it has a Main text decision, how it was reached and
// why not when it has none, and the sections it would analyse or leave out.
type PushCheck struct {
	EPUBVersion       string          `json:"epub_version"`
	Extractable       bool            `json:"extractable"`
	ExtractionFailure string          `json:"extraction_failure,omitempty"`
	MainTextDecision  string          `json:"main_text_decision"`
	MainTextSource    string          `json:"main_text_source"`
	UndeclaredReason  string          `json:"undeclared_reason,omitempty"`
	Units             []PushCheckUnit `json:"units"`
}

// ExtractionFailureCode names why extraction failed: one of no_rootfile,
// no_package, no_identifier, no_readable_text, or malformed for any other
// error.
func ExtractionFailureCode(err error) string {
	switch {
	case errors.Is(err, ErrNoRootfile):
		return "no_rootfile"
	case errors.Is(err, ErrNoPackage):
		return "no_package"
	case errors.Is(err, ErrNoIdentifier):
		return "no_identifier"
	case errors.Is(err, ErrNoReadableText):
		return "no_readable_text"
	default:
		return "malformed"
	}
}

// CheckPush reports the Main text decision of an EPUB without writing
// anything. It reuses the container check, extraction and Main text
// identification import uses.
func CheckPush(data []byte) PushCheck {
	files, err := openEPUB(data)
	if err != nil {
		return unextractablePushCheck(ExtractionFailureCode(err))
	}
	pkg, _, err := readPackage(files)
	if err != nil {
		return unextractablePushCheck(ExtractionFailureCode(err))
	}
	extraction, err := ExtractV2(data)
	if err != nil {
		return unextractablePushCheck(ExtractionFailureCode(err))
	}
	units := extraction.Book.ExtractedUnits.Units
	selection := IdentifyMainText(units)
	check := PushCheck{
		EPUBVersion:      pkg.Version,
		Extractable:      true,
		MainTextDecision: MainTextDecisionNone,
		MainTextSource:   MainTextSourceWholeSnapshot,
	}
	switch {
	case selection.Identified:
		check.MainTextDecision = MainTextDecisionDeclared
		check.MainTextSource = MainTextSourceLandmarks
	case selection.Distributor.Recognised:
		check.MainTextDecision = MainTextDecisionRecognised
		check.MainTextSource = MainTextSourceDistributor
	case selection.Convention.Excludes():
		check.MainTextDecision = MainTextDecisionRecognised
		check.MainTextSource = MainTextSourceMarkupConvention
	default:
		check.UndeclaredReason = pushCheckUndeclaredReason(units, pkg)
	}
	check.Units = pushCheckUnits(units, selection)
	return check
}

// pushCheckUnits lists the extracted units in extraction order, marking the
// ones the Main text selection selects.
func pushCheckUnits(units []ExtractedUnit, selection MainTextSelection) []PushCheckUnit {
	selected := make(map[string]struct{}, len(selection.SelectedUnitIDs))
	for _, id := range selection.SelectedUnitIDs {
		selected[id] = struct{}{}
	}
	listed := make([]PushCheckUnit, len(units))
	for i, unit := range units {
		_, mainText := selected[unit.ID]
		listed[i] = PushCheckUnit{
			Title:      unit.Title,
			Characters: len([]rune(unit.Text)),
			MainText:   mainText,
		}
	}
	return listed
}

func unextractablePushCheck(failure string) PushCheck {
	return PushCheck{
		Extractable:       false,
		ExtractionFailure: failure,
		MainTextDecision:  MainTextDecisionNone,
		MainTextSource:    MainTextSourceWholeSnapshot,
		UndeclaredReason:  UndeclaredReasonNotExtractable,
		Units:             []PushCheckUnit{},
	}
}

// pushCheckUndeclaredReason is the first reason that explains why a file
// without a Main text decision was not decided.
func pushCheckUndeclaredReason(units []ExtractedUnit, pkg packageDoc) string {
	bodyMatterUnits := 0
	for _, unit := range units {
		if hasLandmark(unit.LandmarkTypes, "bodymatter") {
			bodyMatterUnits++
		}
	}
	switch {
	case bodyMatterUnits > 1:
		return UndeclaredReasonAmbiguousBodyMatter
	case bodyMatterUnits == 1:
		return UndeclaredReasonMainTextEmpty
	case epubVersionBelow3(pkg.Version) && guideDeclaresMainText(pkg.Guide):
		return UndeclaredReasonEPUB2GuideDeclares
	case epubVersionBelow3(pkg.Version):
		return UndeclaredReasonEPUB2
	default:
		return UndeclaredReasonNoBodyMatter
	}
}

// epubVersionBelow3 reports whether the package version attribute's major
// number is below 3. A blank or unparseable version is not treated as EPUB 2.
func epubVersionBelow3(version string) bool {
	major := strings.TrimSpace(version)
	if dot := strings.IndexByte(major, '.'); dot >= 0 {
		major = major[:dot]
	}
	number, err := strconv.Atoi(major)
	return err == nil && number < 3
}

func guideDeclaresMainText(guide []guideReference) bool {
	for _, reference := range guide {
		declared := strings.TrimSpace(strings.ToLower(reference.Type))
		if _, ok := guideDeclaredMainTextTypes[declared]; ok {
			return true
		}
	}
	return false
}
