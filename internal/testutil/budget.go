package testutil

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BudgetRepetitionsEnv names the environment variable that sets how many times
// a repeatable wall-clock budget operation runs. Every repetition is logged and
// the test judges its documented summary (for example the fastest run or the
// median); an unset variable means one run, so `make test-budget` behaves as
// before unless it is set.
const BudgetRepetitionsEnv = "MOUSEION_TEST_BUDGET_REPETITIONS"

// ParseBudgetRepetitions interprets a repetition count. An empty value means
// one run; anything else must be a positive whole number.
func ParseBudgetRepetitions(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 1, nil
	}
	repetitions, err := strconv.Atoi(value)
	if err != nil || repetitions < 1 {
		return 0, fmt.Errorf("%s must be a positive whole number, got %q", BudgetRepetitionsEnv, value)
	}
	return repetitions, nil
}

// BudgetRepetitions reads the repetition count from the environment.
func BudgetRepetitions() (int, error) {
	return ParseBudgetRepetitions(os.Getenv(BudgetRepetitionsEnv))
}

// FastestRun returns the shortest of the measured runs. Every budget operation
// runs at least once, so it panics on an empty slice, where there is no run to
// judge.
func FastestRun(runs []time.Duration) time.Duration {
	if len(runs) == 0 {
		panic("testutil.FastestRun called with no runs")
	}
	fastest := runs[0]
	for _, run := range runs[1:] {
		if run < fastest {
			fastest = run
		}
	}
	return fastest
}

// MedianRun returns the middle value of the measured runs, averaging the two
// middle values for an even count. It sorts a copy so the caller's slice stays
// in measurement order and panics on an empty slice, where there is no run to
// judge.
func MedianRun(runs []time.Duration) time.Duration {
	if len(runs) == 0 {
		panic("testutil.MedianRun called with no runs")
	}
	sorted := append([]time.Duration(nil), runs...)
	slices.Sort(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

// BudgetRunLog formats one repetition's log line for a repeatable timed
// operation.
func BudgetRunLog(what string, run, runs int, elapsed time.Duration) string {
	return fmt.Sprintf("%s run %d of %d took %s", what, run, runs, elapsed)
}

// BudgetSingleRunLog formats the log line of an operation measured once because
// it changes state, so repeating it would change what later runs see.
func BudgetSingleRunLog(what string, elapsed time.Duration) string {
	return fmt.Sprintf("%s took %s (single run: the operation changes state)", what, elapsed)
}

// BudgetVerdictLog formats the per-operation verdict line. It names the fastest
// run and the budget so a later reader of the test log can report both.
func BudgetVerdictLog(what string, fastest time.Duration, runs int, budget time.Duration) string {
	return fmt.Sprintf("%s fastest run %s of %d, budget %s", what, fastest, runs, budget)
}

// BudgetMedianVerdictLog formats the per-operation verdict line for a budget
// judged by the median run. It names the median and the budget so a later reader
// of the test log can report both.
func BudgetMedianVerdictLog(what string, median time.Duration, runs int, budget time.Duration) string {
	return fmt.Sprintf("%s median run %s of %d, budget %s", what, median, runs, budget)
}
