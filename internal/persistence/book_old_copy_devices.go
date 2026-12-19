package persistence

import (
	"context"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookOldCopyDevices is the owner's Devices whose latest report linked to the
// Book came after its current Library file became current under a Document
// digest the Book's current content revision does not accept, with the latest
// report time and how many of the Device's Read spans from that same copy are
// unplaced as another file in the current analysis (spec #4295).
func (s *PostgresStore) BookOldCopyDevices(ctx context.Context, owner, bookID string) (domain.BookOldCopyDevices, error) {
	rows, err := s.queries().BookOldCopyDevices(ctx, sqlcgen.BookOldCopyDevicesParams{Owner: owner, Book: bookID})
	if err != nil {
		return domain.BookOldCopyDevices{}, err
	}
	devices := domain.BookOldCopyDevices{Devices: make([]domain.BookOldCopyDevice, 0, len(rows))}
	for _, row := range rows {
		devices.Devices = append(devices.Devices, domain.BookOldCopyDevice{
			Name:                 row.DeviceName,
			LastReportAt:         row.LastReportAt,
			AnotherFileReadSpans: int(row.AnotherFileCount),
		})
	}
	return devices, nil
}
