package classical

import (
	"errors"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// LegacyRowsReason is the stable learner-facing reason paired with the
// domain's legacy-rows code. Startup retries the conversion, so a restart is
// the one action that actually exists; the copy never asks for a conversion
// command the product does not have.
const LegacyRowsReason = "Adding is unavailable while this installation converts its legacy Ancient Greek rows. Restart Mouseion to retry the conversion. Existing Books stay readable. Code: " + string(domain.BookPreparationCodeClassicalCatalogLegacyRows) + "."

// ErrLegacyRows refuses an Add while the installation still holds legacy rows.
var ErrLegacyRows = errors.New("classical: legacy " + Language + " rows exist (" + string(domain.BookPreparationCodeClassicalCatalogLegacyRows) + ")")

// AddedBook is the outcome of adding one Reading unit for one learner.
type AddedBook struct {
	ReadingUnitKey string
	BookID         string
	Created        bool
}

// AddReport is the outcome of one catalog Add. A whole-work Add reports one
// entry per current Reading unit in constituent-book order.
type AddReport struct {
	Books []AddedBook
}

// CreatedBooks counts the Books this Add created. Re-adding an existing Book
// reports it as opened instead.
func (r AddReport) CreatedBooks() int {
	created := 0
	for _, book := range r.Books {
		if book.Created {
			created++
		}
	}
	return created
}

// OwnedReadingUnit is one learner Book associated with a Reading unit. It
// carries no preparation state: the catalog only needs ownership.
type OwnedReadingUnit struct {
	ReadingUnitKey string
	BookID         string
}

// Unit returns the Work and unit that carry a Reading-unit key.
func (c *Catalog) Unit(key string) (CatalogWork, CatalogUnit, bool) {
	for _, work := range c.works {
		for _, unit := range work.Units {
			if unit.Key == key {
				return work, unit, true
			}
		}
	}
	return CatalogWork{}, CatalogUnit{}, false
}
