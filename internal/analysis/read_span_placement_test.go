package analysis

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnqueueMissingReadSpanPlacementsNeedsAConfiguredService(t *testing.T) {
	var service *Service

	err := service.EnqueueMissingReadSpanPlacements(context.Background())

	require.Error(t, err)
}

func TestEnqueueRefusedReadSpanPlacementsNeedsAConfiguredService(t *testing.T) {
	var service *Service

	err := service.EnqueueRefusedReadSpanPlacements(context.Background())

	require.Error(t, err)
}
