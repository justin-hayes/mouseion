package analysis

import "time"

// fixedTriggerClock is the clock a test hands a worker or writer whose Study
// planner trigger it does not inspect. Triggers stay unique at one instant, so
// a fixed time is enough.
func fixedTriggerClock() time.Time { return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC) }
