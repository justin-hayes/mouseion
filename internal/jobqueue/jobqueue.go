// Package jobqueue holds the River queue and kind names shared by the packages
// that submit and work those jobs. It imports only the standard library so a
// package that owns no database code can name a queue without reaching one.
package jobqueue

const (
	// PreparationCatchUpQueue is the one durable switchover job that prepares
	// every Book in Reading without a current analysis.
	PreparationCatchUpQueue = "prepare_books_in_reading"
	// ClassicalPreparationQueue is the dedicated serial queue classical Books
	// prepare on. It is never the shared analysis queue, so a whole-work move
	// never delays EPUB analysis.
	ClassicalPreparationQueue = "classical_preparation"
	// ClassicalGenerationQueue is the serial queue generation shares with Classical
	// preparation. A generation job is its own kind, but it never runs beside a
	// preparation for the same installation.
	ClassicalGenerationQueue = ClassicalPreparationQueue
	// ClassicalGenerationCatchUpKind is the Device-file sweep that runs at
	// every startup. It shares the serial classical queue with preparation.
	ClassicalGenerationCatchUpKind = "generate_classical_library_files_in_reading"
)
