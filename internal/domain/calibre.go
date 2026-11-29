package domain

import "time"

// CalibreLibrary is a named credential a learner issues for the Mouseion
// plugin in one Calibre library. It is not a Device.
type CalibreLibrary struct {
	ID         string
	Name       string
	Username   string
	CreatedAt  time.Time
	LastPushAt *time.Time
	RevokedAt  *time.Time
}
