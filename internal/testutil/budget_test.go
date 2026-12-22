package testutil_test

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseBudgetRepetitionsDefaultsToOne(t *testing.T) {
	repetitions, err := testutil.ParseBudgetRepetitions("")

	require.NoError(t, err)
	assert.Equal(t, 1, repetitions)
}

func TestParseBudgetRepetitionsReadsAPositiveCount(t *testing.T) {
	repetitions, err := testutil.ParseBudgetRepetitions("3")

	require.NoError(t, err)
	assert.Equal(t, 3, repetitions)
}

func TestParseBudgetRepetitionsRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"0", "-1", "abc"} {
		t.Run(value, func(t *testing.T) {
			_, err := testutil.ParseBudgetRepetitions(value)

			require.Error(t, err)
			assert.ErrorContains(t, err, testutil.BudgetRepetitionsEnv)
		})
	}
}

func TestBudgetRepetitionsReadsTheEnvironment(t *testing.T) {
	t.Setenv(testutil.BudgetRepetitionsEnv, "4")

	repetitions, err := testutil.BudgetRepetitions()

	require.NoError(t, err)
	assert.Equal(t, 4, repetitions)
}

func TestFastestRunPicksTheShortest(t *testing.T) {
	fastest := testutil.FastestRun([]time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond})

	assert.Equal(t, 10*time.Millisecond, fastest)
}

func TestMedianRunPicksTheMiddleValue(t *testing.T) {
	median := testutil.MedianRun([]time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond})

	assert.Equal(t, 20*time.Millisecond, median)
}

func TestMedianRunAveragesTheTwoMiddleValuesWhenEven(t *testing.T) {
	median := testutil.MedianRun([]time.Duration{40 * time.Millisecond, 10 * time.Millisecond, 30 * time.Millisecond, 20 * time.Millisecond})

	assert.Equal(t, 25*time.Millisecond, median)
}

func TestMedianRunReturnsTheSingleRun(t *testing.T) {
	median := testutil.MedianRun([]time.Duration{12 * time.Millisecond})

	assert.Equal(t, 12*time.Millisecond, median)
}

func TestMedianRunLeavesTheMeasurementOrderAlone(t *testing.T) {
	runs := []time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond}

	_ = testutil.MedianRun(runs)

	assert.Equal(t, []time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond}, runs)
}

func TestMedianRunPanicsWithNoRuns(t *testing.T) {
	assert.PanicsWithValue(t, "testutil.MedianRun called with no runs", func() {
		testutil.MedianRun(nil)
	})
}

func TestBudgetRunLogNamesTheRunAndTheCount(t *testing.T) {
	line := testutil.BudgetRunLog("the page", 2, 3, 12*time.Millisecond)

	assert.Equal(t, "the page run 2 of 3 took 12ms", line)
}

func TestBudgetSingleRunLogSaysTheOperationChangesState(t *testing.T) {
	line := testutil.BudgetSingleRunLog("declining the batch", 12*time.Millisecond)

	assert.Equal(t, "declining the batch took 12ms (single run: the operation changes state)", line)
}

func TestBudgetVerdictLogNamesTheFastestRunAndTheBudget(t *testing.T) {
	line := testutil.BudgetVerdictLog("the page", 12*time.Millisecond, 3, 300*time.Millisecond)

	assert.Equal(t, "the page fastest run 12ms of 3, budget 300ms", line)
}

func TestBudgetMedianVerdictLogNamesTheMedianRunAndTheBudget(t *testing.T) {
	line := testutil.BudgetMedianVerdictLog("the page", 12*time.Millisecond, 3, 300*time.Millisecond)

	assert.Equal(t, "the page median run 12ms of 3, budget 300ms", line)
}
