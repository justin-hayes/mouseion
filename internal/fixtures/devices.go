package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"context"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// DeviceStore keeps Devices in memory for the fixture server.
type DeviceStore struct {
	mu      sync.Mutex
	devices []fixtureDevice
}

type fixtureDevice struct {
	owner  string
	device domain.Device
}

func NewDeviceStore() *DeviceStore { return &DeviceStore{} }

func (s *DeviceStore) CreateDevice(_ context.Context, ownerID, name, username, _ string) (domain.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if d.device.Username == username {
			return domain.Device{}, auth.ErrDeviceUsernameTaken
		}
	}
	device := domain.Device{ID: username, Name: name, Username: username, CreatedAt: time.Now().UTC()}
	s.devices = append(s.devices, fixtureDevice{owner: ownerID, device: device})
	return device, nil
}

func (s *DeviceStore) ListDevices(_ context.Context, ownerID string) ([]domain.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Device
	for _, d := range s.devices {
		if d.owner == ownerID {
			out = append(out, d.device)
		}
	}
	return out, nil
}

// RevokeDevice marks the owner's active Device revoked.
func (s *DeviceStore) RevokeDevice(_ context.Context, ownerID, deviceID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.devices {
		d := &s.devices[i]
		if d.owner == ownerID && d.device.ID == deviceID && d.device.RevokedAt == nil {
			d.device.RevokedAt = &at
			return nil
		}
	}
	return auth.ErrDeviceNotFound
}

// SeedLastSeen records when the Device was last heard from, for the browser
// scenarios that show local times. An unknown Device is ignored.
func (s *DeviceStore) SeedLastSeen(deviceID string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.devices {
		if s.devices[i].device.ID == deviceID {
			s.devices[i].device.LastSeenAt = &at
		}
	}
}

// DeviceByUsername is not used by the fixture server, which serves no device
// protocol; it reports every Device as unknown.
func (*DeviceStore) DeviceByUsername(context.Context, string) (auth.DeviceRecord, error) {
	return auth.DeviceRecord{}, auth.ErrDeviceNotFound
}

// TouchDevice does nothing; the fixture server serves no device protocol.
func (*DeviceStore) TouchDevice(context.Context, string, time.Time) error { return nil }

// CalibreLibraryStore keeps Calibre libraries in memory for the fixture server.
type CalibreLibraryStore struct {
	mu        sync.Mutex
	libraries []fixtureCalibreLibrary
}

type fixtureCalibreLibrary struct {
	owner   string
	library domain.CalibreLibrary
}

func NewCalibreLibraryStore() *CalibreLibraryStore { return &CalibreLibraryStore{} }

func (s *CalibreLibraryStore) CreateCalibreLibrary(_ context.Context, ownerID, name, username, _ string) (domain.CalibreLibrary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.libraries {
		if l.library.Username == username {
			return domain.CalibreLibrary{}, auth.ErrCalibreUsernameTaken
		}
	}
	library := domain.CalibreLibrary{ID: username, Name: name, Username: username, CreatedAt: time.Now().UTC()}
	s.libraries = append(s.libraries, fixtureCalibreLibrary{owner: ownerID, library: library})
	return library, nil
}

func (s *CalibreLibraryStore) ListCalibreLibraries(_ context.Context, ownerID string) ([]domain.CalibreLibrary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.CalibreLibrary
	for _, l := range s.libraries {
		if l.owner == ownerID {
			out = append(out, l.library)
		}
	}
	return out, nil
}

// RevokeCalibreLibrary revokes the owner's active Calibre library; any other id is not found.
func (s *CalibreLibraryStore) RevokeCalibreLibrary(_ context.Context, ownerID, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.libraries {
		l := &s.libraries[i]
		if l.library.ID == id && l.owner == ownerID && l.library.RevokedAt == nil {
			l.library.RevokedAt = &at
			return nil
		}
	}
	return auth.ErrCalibreLibraryNotFound
}

// CalibreLibraryByUsername is not used by the fixture server, which serves no
// push surface; it reports every Calibre library as unknown.
func (*CalibreLibraryStore) CalibreLibraryByUsername(context.Context, string) (auth.CalibreLibraryRecord, error) {
	return auth.CalibreLibraryRecord{}, auth.ErrCalibreLibraryNotFound
}
