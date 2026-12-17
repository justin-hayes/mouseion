package classical

import (
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestClassicalPreparationFailureClassification(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		err   error
		stage domain.BookPreparationStage
		code  domain.BookPreparationCode
	}{
		{name: "nil", err: nil, stage: domain.BookPreparationStageNone},
		{name: "withdrawn", err: domain.ErrWithdrawnClassicalDefinition, stage: domain.BookPreparationStageWithdrawn, code: domain.BookPreparationCodeClassicalWithdrawn},
		{name: "legacy", err: ErrLegacyRows, stage: domain.BookPreparationStageCatalog, code: domain.BookPreparationCodeClassicalCatalogLegacyRows},
		{name: "download", err: &PreparationError{Code: domain.BookPreparationCodeSourceDownloadFailed}, stage: domain.BookPreparationStageFetch, code: domain.BookPreparationCodeSourceDownloadFailed},
		{name: "pin mismatch", err: &PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourcePinMismatch},
		{name: "oversize", err: &PreparationError{Code: domain.BookPreparationCodeSourceOversize}, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceOversize},
		{name: "layer", err: &PreparationError{Code: domain.BookPreparationCodeSourceLayerUnknown}, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceLayerUnknown},
		{name: "adapter", err: &PreparationError{Code: domain.BookPreparationCodeSourceMalformed}, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceAdapterRefused},
		{name: "unknown import code", err: &PreparationError{Code: domain.BookPreparationCodeSourceReadFailed}, stage: domain.BookPreparationStageImport, code: domain.BookPreparationCodeClassicalFailed},
		{name: "generic", err: errors.New("write failed"), stage: domain.BookPreparationStageImport, code: domain.BookPreparationCodeClassicalFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stage, code := ClassicalPreparationFailure(tt.err)
			assert.Equal(t, tt.stage, stage)
			assert.Equal(t, tt.code, code)
		})
	}
}
