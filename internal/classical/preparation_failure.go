package classical

import (
	"errors"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ClassicalPreparationFailure returns the stable stage and code to record for a
// failed preparation. It never returns error text, source text or Greek. The
// stage is read from the domain's one code-to-stage table.
func ClassicalPreparationFailure(err error) (domain.BookPreparationStage, domain.BookPreparationCode) {
	code := classicalPreparationFailureCode(err)
	if code == "" {
		return domain.BookPreparationStageNone, ""
	}
	return domain.ClassicalPreparationStageForCode(code), code
}

// classicalPreparationFailureCode maps a preparation error to the stable code
// recorded for it. Adapter refusals collapse to their one aggregate code, and
// an unrecognised import failure uses the import-stage code.
func classicalPreparationFailureCode(err error) domain.BookPreparationCode {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, domain.ErrWithdrawnClassicalDefinition):
		return domain.BookPreparationCodeClassicalWithdrawn
	case errors.Is(err, ErrLegacyRows):
		return domain.BookPreparationCodeClassicalCatalogLegacyRows
	}
	if importErr, ok := errors.AsType[*PreparationError](err); ok {
		switch importErr.Code {
		case domain.BookPreparationCodeSourceDownloadFailed,
			domain.BookPreparationCodeSourcePinMismatch,
			domain.BookPreparationCodeSourceOversize,
			domain.BookPreparationCodeSourceLayerUnknown:
			return importErr.Code
		case domain.BookPreparationCodeSourceFormatUnknown,
			domain.BookPreparationCodeSourceMalformed, domain.BookPreparationCodeSourceUnknownPOS,
			domain.BookPreparationCodeInterpretationUnknown, domain.BookPreparationCodeSentenceUnassigned,
			domain.BookPreparationCodeSentenceAmbiguous, domain.BookPreparationCodeCitationRangeEmpty:
			return domain.BookPreparationCodeSourceAdapterRefused
		case domain.BookPreparationCodeNone, domain.BookPreparationCodeCatalogEntryMissing,
			domain.BookPreparationCodeSourceAdapterRefused, domain.BookPreparationCodeSourceReadFailed,
			domain.BookPreparationCodeOpeningMissing, domain.BookPreparationCodeLibraryFileMissing,
			domain.BookPreparationCodeEPUBImportFailed, domain.BookPreparationCodeClassicalWithdrawn,
			domain.BookPreparationCodeClassicalCatalogLegacyRows, domain.BookPreparationCodeClassicalFailed,
			domain.BookPreparationCodeClassicalGenerationMismatch,
			domain.BookPreparationCodeClassicalGenerationFailed,
			domain.BookPreparationCodeDefinitionWithdrawn, domain.BookPreparationCodeAnalysisFailed,
			domain.BookPreparationCodeDependencyParsingUnavailable,
			domain.BookPreparationCodeAnalysisInterrupted:
		}
	}
	return domain.BookPreparationCodeClassicalFailed
}
