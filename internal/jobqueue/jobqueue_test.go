package jobqueue

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestQueueAndKindStringsAreStable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "preparation catch-up queue", got: PreparationCatchUpQueue, want: "prepare_books_in_reading"},
		{name: "classical preparation queue", got: ClassicalPreparationQueue, want: "classical_preparation"},
		{name: "classical generation queue", got: ClassicalGenerationQueue, want: "classical_preparation"},
		{name: "classical generation catch-up kind", got: ClassicalGenerationCatchUpKind, want: "generate_classical_library_files_in_reading"},
		{name: "object cleanup queue", got: ObjectCleanupQueue, want: "object_cleanup"},
		{name: "object cleanup sweep kind", got: ObjectCleanupSweepKind, want: "sweep_unreferenced_objects"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.got)
		})
	}
	assert.Equal(t, ClassicalPreparationQueue, ClassicalGenerationQueue)
}
