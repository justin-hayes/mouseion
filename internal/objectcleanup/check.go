package objectcleanup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// ReferenceLister lists every distinct full bucket key any database row
// references, of any owner. *persistence.PostgresStore implements it.
type ReferenceLister interface {
	ReferencedObjectKeys(ctx context.Context) ([]string, error)
}

// CheckReport is the outcome of checking every referenced object. Missing and
// Damaged hold the full bucket key of each problem, in the order the keys were
// listed.
type CheckReport struct {
	Checked int
	Missing []string
	Damaged []string
}

// Failed reports whether any referenced object is missing or damaged.
func (r CheckReport) Failed() bool {
	return len(r.Missing) > 0 || len(r.Damaged) > 0
}

// CheckObjects verifies every object key any database row references: the
// object must exist, and the SHA-256 of its bytes must match the key below its
// prefix (ADR 0199 §4). A missing object is reported as missing, and an object
// whose bytes do not match its key is reported as damaged; the check continues
// past either. A database or store failure stops the check and is returned as
// an error rather than reported as a missing object.
//
// A new kind of file must be added to ReferenceLister's query and to
// persistence.ObjectReferenced, and its prefix to sweepPrefixes, so the sweep
// keeps its objects and this check verifies them.
func CheckObjects(ctx context.Context, objects objectstore.Store, references ReferenceLister) (CheckReport, error) {
	if objects == nil || references == nil {
		return CheckReport{}, errors.New("object check: objects and references are required")
	}
	// A missing bucket also reports ErrNotFound on Get, which would look like
	// every key is missing. Check the bucket first so a store failure stops the
	// check.
	if err := objects.CheckBucket(ctx); err != nil {
		return CheckReport{}, fmt.Errorf("object check: check bucket: %w", err)
	}
	keys, err := references.ReferencedObjectKeys(ctx)
	if err != nil {
		return CheckReport{}, fmt.Errorf("object check: list referenced keys: %w", err)
	}
	report := CheckReport{Checked: len(keys)}
	for _, key := range keys {
		data, err := objects.Get(ctx, key)
		switch {
		case errors.Is(err, objectstore.ErrNotFound):
			report.Missing = append(report.Missing, key)
			continue
		case err != nil:
			return CheckReport{}, fmt.Errorf("object check: read %s: %w", key, err)
		}
		if !objectMatchesKey(key, data) {
			report.Damaged = append(report.Damaged, key)
		}
	}
	return report, nil
}

// objectMatchesKey reports whether the SHA-256 of data equals the key's digest
// below one of Mouseion's object prefixes.
func objectMatchesKey(key string, data []byte) bool {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	for _, prefix := range sweepPrefixes {
		if expected, ok := strings.CutPrefix(key, prefix); ok {
			return expected == digest
		}
	}
	return false
}

// WriteCheckReport prints one line per problem, then the summary line:
//
//	missing <key>
//	damaged <key>
//	checked N objects: M missing, D damaged
func WriteCheckReport(w io.Writer, report CheckReport) error {
	for _, key := range report.Missing {
		if _, err := fmt.Fprintf(w, "missing %s\n", key); err != nil {
			return err
		}
	}
	for _, key := range report.Damaged {
		if _, err := fmt.Fprintf(w, "damaged %s\n", key); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "checked %d objects: %d missing, %d damaged\n",
		report.Checked, len(report.Missing), len(report.Damaged))
	return err
}
