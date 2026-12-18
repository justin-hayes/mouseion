package domain

import "errors"

// ErrObjectRead reports a failed read from the object store: a missing
// referenced object, an unreachable store or an unconfigured store. Handlers
// that serve stored bytes answer it with 503 (ADR 0199 §8); a missing database
// row stays ErrNotFound.
var ErrObjectRead = errors.New("domain: object store read failed")
