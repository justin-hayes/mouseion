package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
)

type memoryDeviceStore struct {
	owners  map[string]string
	touches int
	devices []domain.Device
	hashes  map[string]string
	taken   int // usernames to refuse before accepting one
	err     error
	// touchErr fails TouchDevice, as a database outage would.
	touchErr error
}

func (s *memoryDeviceStore) CreateDevice(_ context.Context, ownerID, name, username, keyHash string) (domain.Device, error) {
	if s.err != nil {
		return domain.Device{}, s.err
	}
	if s.taken > 0 {
		s.taken--
		return domain.Device{}, ErrDeviceUsernameTaken
	}
	for _, d := range s.devices {
		if d.Username == username {
			return domain.Device{}, ErrDeviceUsernameTaken
		}
	}
	d := domain.Device{ID: username, Name: name, Username: username, CreatedAt: time.Now()}
	s.devices = append(s.devices, d)
	if s.hashes == nil {
		s.hashes = map[string]string{}
	}
	s.hashes[username] = keyHash
	if s.owners == nil {
		s.owners = map[string]string{}
	}
	s.owners[username] = ownerID
	return d, nil
}

func (s *memoryDeviceStore) DeviceByUsername(_ context.Context, username string) (DeviceRecord, error) {
	for _, d := range s.devices {
		if d.Username == username {
			return DeviceRecord{Device: d, OwnerID: s.owners[username], KeyHash: s.hashes[username]}, nil
		}
	}
	return DeviceRecord{}, ErrDeviceNotFound
}

func (s *memoryDeviceStore) TouchDevice(_ context.Context, _ string, seenAt time.Time) error {
	if s.touchErr != nil {
		return s.touchErr
	}
	s.touches++
	for i := range s.devices {
		s.devices[i].LastSeenAt = &seenAt
	}
	return nil
}

func (s *memoryDeviceStore) RevokeDevice(_ context.Context, ownerID, deviceID string, at time.Time) error {
	for i := range s.devices {
		if s.devices[i].ID == deviceID && s.owners[deviceID] == ownerID && s.devices[i].RevokedAt == nil {
			s.devices[i].RevokedAt = &at
			return nil
		}
	}
	return ErrDeviceNotFound
}

func (s *memoryDeviceStore) ListDevices(context.Context, string) ([]domain.Device, error) {
	return s.devices, nil
}

var (
	devicePasswordShape = regexp.MustCompile(`^[2-9a-hjkmnp-z]{4}(-[2-9a-hjkmnp-z]{4}){3}$`)
	deviceUsernameShape = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*-[2-9a-hjkmnp-z]{4}$`)
)

func TestIssueDeviceCredentialShapeAndStorage(t *testing.T) {
	store := &memoryDeviceStore{}
	cred, err := NewDeviceService(store, time.Now).IssueDevice(context.Background(), "owner", "  Palma  ")
	if err != nil {
		t.Fatal(err)
	}
	if cred.Device.Name != "Palma" || !strings.HasPrefix(cred.Device.Username, "palma-") || !deviceUsernameShape.MatchString(cred.Device.Username) {
		t.Fatalf("device = %+v", cred.Device)
	}
	if !devicePasswordShape.MatchString(cred.Password) {
		t.Fatalf("password %q has the wrong shape", cred.Password)
	}
	key := DeviceKey(cred.Password)
	sum := sha256.Sum256([]byte(key))
	if got := store.hashes[cred.Device.Username]; got != hex.EncodeToString(sum[:]) || got != DeviceKeyHash(key) {
		t.Fatalf("stored hash = %q", got)
	}
	if strings.Contains(store.hashes[cred.Device.Username], cred.Password) {
		t.Fatal("stored value contains the password")
	}
}

func TestDeviceKeyIsLowercaseMD5Hex(t *testing.T) {
	if got := DeviceKey("abc"); got != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("DeviceKey = %q", got)
	}
}

func TestIssueDeviceUsernamesAreUniqueForCollidingSlugs(t *testing.T) {
	store := &memoryDeviceStore{}
	svc := NewDeviceService(store, time.Now)
	seen := map[string]bool{}
	for range 50 {
		cred, err := svc.IssueDevice(context.Background(), "owner", "Palma!")
		if err != nil {
			t.Fatal(err)
		}
		if seen[cred.Device.Username] {
			t.Fatalf("duplicate username %q", cred.Device.Username)
		}
		seen[cred.Device.Username] = true
	}
}

func TestIssueDeviceRetriesTakenUsernameAndGivesUp(t *testing.T) {
	store := &memoryDeviceStore{taken: deviceIssueAttempts - 1}
	if _, err := NewDeviceService(store, time.Now).IssueDevice(context.Background(), "owner", "Palma"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	store = &memoryDeviceStore{taken: deviceIssueAttempts}
	if _, err := NewDeviceService(store, time.Now).IssueDevice(context.Background(), "owner", "Palma"); err == nil || errors.Is(err, ErrDeviceUsernameTaken) {
		t.Fatalf("exhausted retries = %v", err)
	}
	boom := errors.New("boom")
	store = &memoryDeviceStore{err: boom}
	if _, err := NewDeviceService(store, time.Now).IssueDevice(context.Background(), "owner", "Palma"); !errors.Is(err, boom) {
		t.Fatalf("store error = %v", err)
	}
}

func TestDeviceNameValidation(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"empty", "", true},
		{"blank", "   ", true},
		{"60 characters", strings.Repeat("a", 60), false},
		{"61 characters", strings.Repeat("a", 61), true},
		{"60 multibyte characters", strings.Repeat("é", 60), false},
		{"padded 60 characters", "  " + strings.Repeat("a", 60) + "  ", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateDeviceName(tc.input)
			if tc.wantErr {
				require.ErrorIs(t, err, ErrInvalidDeviceName)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, strings.TrimSpace(tc.input), got)
		})
	}
	_, err := NewDeviceService(&memoryDeviceStore{}, time.Now).IssueDevice(context.Background(), "owner", " ")
	require.ErrorIs(t, err, ErrInvalidDeviceName)
}

func TestDeviceSlug(t *testing.T) {
	tests := []struct{ name, input, want string }{
		{"plain", "Palma", "palma"},
		{"punctuation", "Kobo  Libra #2", "kobo-libra-2"},
		{"edge hyphens", "--Pocket--", "pocket"},
		{"no ASCII", "Ελληνικά", "device"},
		{"truncated", "a very long device name ok", "a-very-long-device-n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, deviceSlug(tc.input))
		})
	}
}

func TestRandomDeviceStringUsesOnlyTheAlphabet(t *testing.T) {
	s, err := randomDeviceString(500)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range s {
		if !strings.ContainsRune(deviceAlphabet, r) {
			t.Fatalf("unexpected %q", r)
		}
	}
	if strings.ContainsAny(deviceAlphabet, "01ilo") {
		t.Fatal("ambiguous characters in the alphabet")
	}
}

func issuedDevice(t *testing.T, store *memoryDeviceStore) (*DeviceService, DeviceCredential) {
	t.Helper()
	svc := NewDeviceService(store, time.Now)
	cred, err := svc.IssueDevice(context.Background(), "owner-1", "Palma")
	if err != nil {
		t.Fatal(err)
	}
	return svc, cred
}

func TestAuthenticateDeviceAcceptsOnlyTheIssuedCredential(t *testing.T) {
	store := &memoryDeviceStore{}
	svc, cred := issuedDevice(t, store)
	ctx := context.Background()
	key := DeviceKey(cred.Password)
	got, err := svc.AuthenticateDevice(ctx, cred.Device.Username, key)
	if err != nil || got.OwnerID != "owner-1" || got.Device.Username != cred.Device.Username {
		t.Fatalf("good credential = %+v, %v", got, err)
	}
	revoked := &memoryDeviceStore{}
	rsvc, rcred := issuedDevice(t, revoked)
	at := time.Now()
	revoked.devices[0].RevokedAt = &at
	tests := []struct {
		name          string
		svc           *DeviceService
		username, key string
	}{
		{"wrong key", svc, cred.Device.Username, DeviceKey("nope")},
		{"uppercase key", svc, cred.Device.Username, strings.ToUpper(key)},
		{"unknown user", svc, "nobody-abcd", key},
		{"empty", svc, "", ""},
		{"revoked device", rsvc, rcred.Device.Username, DeviceKey(rcred.Password)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.svc.AuthenticateDevice(ctx, tc.username, tc.key)
			require.ErrorIs(t, err, ErrInvalidDeviceCredential)
		})
	}
	if store.touches != 1 {
		t.Errorf("refusals recorded last seen: touches = %d, want 1 (the good login)", store.touches)
	}
}

func TestAuthenticateDeviceRecordsLastSeenAtMostOncePerMinute(t *testing.T) {
	store := &memoryDeviceStore{}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	svc := NewDeviceService(store, func() time.Time { return now })
	cred, err := svc.IssueDevice(context.Background(), "owner-1", "Palma")
	if err != nil {
		t.Fatal(err)
	}
	key := DeviceKey(cred.Password)
	touches := 0
	for _, step := range []struct {
		advance time.Duration
		touches int
	}{{0, 1}, {30 * time.Second, 1}, {31 * time.Second, 2}, {59 * time.Second, 2}, {time.Second, 3}} {
		now = now.Add(step.advance)
		got, err := svc.AuthenticateDevice(context.Background(), cred.Device.Username, key)
		if err != nil {
			t.Fatal(err)
		}
		if got.Device.LastSeenAt == nil {
			t.Fatal("last seen not set on the returned Device")
		}
		if store.touches != step.touches {
			t.Fatalf("after +%v touches = %d, want %d", step.advance, store.touches, step.touches)
		}
		if store.touches > touches {
			touches = store.touches
			if !got.Device.LastSeenAt.Equal(now) {
				t.Fatalf("after +%v last seen = %v, want %v", step.advance, got.Device.LastSeenAt, now)
			}
		}
	}
}

func TestAuthenticateDeviceReportsStoreFailure(t *testing.T) {
	svc := NewDeviceService(&failingDeviceLookup{}, time.Now)
	_, err := svc.AuthenticateDevice(context.Background(), "u", "k")
	if err == nil || errors.Is(err, ErrInvalidDeviceCredential) {
		t.Fatalf("err = %v, want the store error", err)
	}
}

func TestAuthenticateDeviceReportsLastSeenFailure(t *testing.T) {
	store := &memoryDeviceStore{}
	svc, cred := issuedDevice(t, store)
	store.touchErr = errors.New("boom")
	_, err := svc.AuthenticateDevice(context.Background(), cred.Device.Username, DeviceKey(cred.Password))
	if !errors.Is(err, store.touchErr) {
		t.Fatalf("err = %v, want the last-seen store error", err)
	}
}

type failingDeviceLookup struct{ memoryDeviceStore }

func (*failingDeviceLookup) DeviceByUsername(context.Context, string) (DeviceRecord, error) {
	return DeviceRecord{}, errors.New("boom")
}

func TestRevokeDeviceRefusesTheCredentialAtOnceAndIsOwnerScoped(t *testing.T) {
	ctx := context.Background()
	store := &memoryDeviceStore{}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	svc := NewDeviceService(store, func() time.Time { return now })
	cred, err := svc.IssueDevice(ctx, "owner-1", "Palma")
	if err != nil {
		t.Fatal(err)
	}
	key := DeviceKey(cred.Password)
	if _, err := svc.AuthenticateDevice(ctx, cred.Device.Username, key); err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeDevice(ctx, "someone-else", cred.Device.ID); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("foreign revoke = %v, want ErrDeviceNotFound", err)
	}
	if err := svc.RevokeDevice(ctx, "owner-1", "unknown"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("unknown revoke = %v, want ErrDeviceNotFound", err)
	}
	if _, err := svc.AuthenticateDevice(ctx, cred.Device.Username, key); err != nil {
		t.Fatalf("refused revokes must leave the Device active: %v", err)
	}
	if err := svc.RevokeDevice(ctx, "owner-1", cred.Device.ID); err != nil {
		t.Fatal(err)
	}
	if got := store.devices[0].RevokedAt; got == nil || !got.Equal(now) {
		t.Fatalf("RevokedAt = %v, want %v", got, now)
	}
	if _, err := svc.AuthenticateDevice(ctx, cred.Device.Username, key); !errors.Is(err, ErrInvalidDeviceCredential) {
		t.Fatalf("revoked auth = %v, want ErrInvalidDeviceCredential", err)
	}
	if err := svc.RevokeDevice(ctx, "owner-1", cred.Device.ID); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("second revoke = %v, want ErrDeviceNotFound", err)
	}
}
