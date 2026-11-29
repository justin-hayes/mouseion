package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPushReplacesLatestReport(t *testing.T) {
	pushedAt := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	latest := LatestPositionReport{Source: PositionSourceProgressSync, DeviceID: "kobo", RecordedAt: pushedAt}
	tests := []struct {
		name   string
		latest LatestPositionReport
		device string
		at     time.Time
		want   bool
	}{
		{"same Device inside the window", latest, "kobo", pushedAt.Add(4*time.Minute + 59*time.Second), true},
		{"same Device in the same instant", latest, "kobo", pushedAt, true},
		{"same Device exactly at the window", latest, "kobo", pushedAt.Add(PushThinningWindow), false},
		{"same Device outside the window", latest, "kobo", pushedAt.Add(time.Hour), false},
		{"another Device inside the window", latest, "phone", pushedAt.Add(time.Minute), false},
		{"manual latest inside the window", LatestPositionReport{Source: PositionSourceManual, RecordedAt: pushedAt}, "kobo", pushedAt.Add(time.Minute), false},
		{"manual latest never matches a Device", LatestPositionReport{Source: PositionSourceManual, DeviceID: "kobo", RecordedAt: pushedAt}, "kobo", pushedAt.Add(time.Minute), false},
		{"push older than the latest report", latest, "kobo", pushedAt.Add(-time.Minute), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, PushReplacesLatestReport(tt.latest, tt.device, tt.at))
		})
	}
}
