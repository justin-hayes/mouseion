package domain

import "fmt"

// JobLifecycleState is the one learner-facing lifecycle shared by every durable
// job on /jobs. Analysis and Classical preparation describe
// themselves with these five values and no other state vocabulary.
type JobLifecycleState string

const (
	JobLifecycleQueued    JobLifecycleState = "queued"
	JobLifecycleRunning   JobLifecycleState = "running"
	JobLifecycleCompleted JobLifecycleState = "completed"
	JobLifecycleFailed    JobLifecycleState = "failed"
	JobLifecycleCancelled JobLifecycleState = "cancelled"
)

// ParseJobLifecycleState parses one of the five stored lifecycle values. It
// rejects any other value with an error naming it, so a row the schema's check
// constraint cannot explain is reported rather than silently mapped.
func ParseJobLifecycleState(value string) (JobLifecycleState, error) {
	state := JobLifecycleState(value)
	switch state {
	case JobLifecycleQueued, JobLifecycleRunning, JobLifecycleCompleted, JobLifecycleFailed, JobLifecycleCancelled:
		return state, nil
	}
	return "", fmt.Errorf("unknown job lifecycle state %q", value)
}

// JobLifecycleForRiverState maps a job state onto the one lifecycle state.
// River's JobState is an open upstream enumeration, so an unrecognised value is
// queued. It also accepts the logical "failed" state the jobs tables record
// where River uses "discarded"; every other value matches a River state.
func JobLifecycleForRiverState(state string) JobLifecycleState {
	switch state {
	case "completed":
		return JobLifecycleCompleted
	case "running":
		return JobLifecycleRunning
	case "cancelled":
		return JobLifecycleCancelled
	case "discarded", "failed":
		return JobLifecycleFailed
	case "available", "pending", "retryable", "scheduled", "queued":
		return JobLifecycleQueued
	default:
		return JobLifecycleQueued
	}
}

// Active reports whether the work is queued or running.
func (s JobLifecycleState) Active() bool {
	return s == JobLifecycleQueued || s == JobLifecycleRunning
}

// Retryable reports whether a settled job can be retried.
func (s JobLifecycleState) Retryable() bool {
	return s == JobLifecycleFailed || s == JobLifecycleCancelled
}
