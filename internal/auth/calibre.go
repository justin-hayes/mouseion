package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// MaxCalibreLibraryNameLength is the longest Calibre library name, in characters.
const MaxCalibreLibraryNameLength = 60

var (
	// ErrInvalidCalibreLibraryName reports an empty or over-long Calibre library name.
	ErrInvalidCalibreLibraryName = errors.New("auth: calibre library name must be 1 to 60 characters")
	// ErrCalibreUsernameTaken is returned by a CalibreLibraryStore when the username exists.
	ErrCalibreUsernameTaken = errors.New("auth: calibre library username already exists")
	// ErrCalibreLibraryNotFound is returned by a CalibreLibraryStore when no
	// Calibre library has the username.
	ErrCalibreLibraryNotFound = errors.New("auth: calibre library not found")
	// ErrInvalidCalibreCredential is the one refusal for an unknown, revoked or
	// wrong Calibre library credential, so a caller cannot tell the cases apart.
	ErrInvalidCalibreCredential = errors.New("auth: invalid calibre library credential")
)

// CalibreLibraryRecord is a stored Calibre library with its owner and key hash,
// for verification.
type CalibreLibraryRecord struct {
	Library domain.CalibreLibrary
	OwnerID string
	KeyHash string
}

// CalibreIdentity is the owner and the Calibre library a verified credential
// belongs to.
type CalibreIdentity struct {
	OwnerID string
	Library domain.CalibreLibrary
}

// CalibreLibraryStore persists Calibre libraries. It is separate from
// DeviceStore: a Calibre library is a different credential kind with its own
// table, so a Device username never matches here and the reverse.
type CalibreLibraryStore interface {
	// CreateCalibreLibrary stores a Calibre library and returns
	// ErrCalibreUsernameTaken when the username already exists.
	CreateCalibreLibrary(ctx context.Context, ownerID, name, username, keyHash string) (domain.CalibreLibrary, error)
	// ListCalibreLibraries returns the owner's Calibre libraries, revoked ones
	// included, oldest first.
	ListCalibreLibraries(ctx context.Context, ownerID string) ([]domain.CalibreLibrary, error)
	// CalibreLibraryByUsername returns the Calibre library, revoked or not, or
	// ErrCalibreLibraryNotFound.
	CalibreLibraryByUsername(ctx context.Context, username string) (CalibreLibraryRecord, error)
	// RevokeCalibreLibrary sets the revocation time of the owner's active
	// Calibre library, or returns ErrCalibreLibraryNotFound when no row matches.
	RevokeCalibreLibrary(ctx context.Context, ownerID, id string, at time.Time) error
}

// CalibreService issues and verifies Calibre library credentials.
type CalibreService struct {
	store CalibreLibraryStore
	// now stamps revocations. The server sets it to the wall clock; a test
	// fixes it to assert the stamp. It is required, so only
	// NewCalibreService sets it.
	now func() time.Time
}

// NewCalibreService returns a CalibreService over store that stamps
// revocations with now.
func NewCalibreService(store CalibreLibraryStore, now func() time.Time) *CalibreService {
	return &CalibreService{store: store, now: now}
}

// CalibreCredential is a newly issued Calibre library with the password shown once.
type CalibreCredential struct {
	Library  domain.CalibreLibrary
	Password string
}

// ValidateCalibreLibraryName trims name and reports whether it is a valid
// Calibre library name.
func ValidateCalibreLibraryName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxCalibreLibraryNameLength {
		return name, ErrInvalidCalibreLibraryName
	}
	return name, nil
}

// IssueCalibreLibrary adds a Calibre library for ownerID and returns its
// credential. The username is a slug of the name plus a random suffix, retried
// while taken. The password is returned once and only its SHA-256 is stored.
// Unlike a Device's, the plugin sends the password itself: there is no
// KOReader wire format to follow, so no MD5.
func (s *CalibreService) IssueCalibreLibrary(ctx context.Context, ownerID, name string) (CalibreCredential, error) {
	name, err := ValidateCalibreLibraryName(name)
	if err != nil {
		return CalibreCredential{}, err
	}
	secret, err := generateCredentialSecret()
	if err != nil {
		return CalibreCredential{}, err
	}
	keyHash := calibreKeyHash(secret)
	slug := credentialSlug(name, "library")
	for range deviceIssueAttempts {
		suffix, err := randomDeviceString(deviceSuffixLength)
		if err != nil {
			return CalibreCredential{}, err
		}
		library, err := s.store.CreateCalibreLibrary(ctx, ownerID, name, slug+"-"+suffix, keyHash)
		if errors.Is(err, ErrCalibreUsernameTaken) {
			continue
		}
		if err != nil {
			return CalibreCredential{}, err
		}
		return CalibreCredential{Library: library, Password: secret}, nil
	}
	return CalibreCredential{}, fmt.Errorf("auth: no free calibre library username for %q after %d attempts", slug, deviceIssueAttempts)
}

// ListCalibreLibraries returns the owner's Calibre libraries.
func (s *CalibreService) ListCalibreLibraries(ctx context.Context, ownerID string) ([]domain.CalibreLibrary, error) {
	return s.store.ListCalibreLibraries(ctx, ownerID)
}

// RevokeCalibreLibrary revokes the owner's Calibre library so its credential
// stops working at once; the library stays listed and nothing it pushed
// changes. It returns ErrCalibreLibraryNotFound for an unknown, another
// owner's or already revoked library.
func (s *CalibreService) RevokeCalibreLibrary(ctx context.Context, ownerID, id string) error {
	return s.store.RevokeCalibreLibrary(ctx, ownerID, id, s.now())
}

// unknownCalibreKeyHash is compared against when no Calibre library has the
// username, so an unknown username costs what a wrong key costs.
var unknownCalibreKeyHash = calibreKeyHash("")

// calibreKeyHash is the value stored for a Calibre library: the lower-case
// SHA-256 hex of the key the plugin sends, which is the issued password.
func calibreKeyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// AuthenticateCalibreLibrary verifies a Calibre library's username and key
// (the password itself) and returns its owner and the library. An unknown username, a revoked library
// and a wrong key all return ErrInvalidCalibreCredential.
func (s *CalibreService) AuthenticateCalibreLibrary(ctx context.Context, username, key string) (CalibreIdentity, error) {
	record, err := s.store.CalibreLibraryByUsername(ctx, username)
	known := err == nil
	if err != nil && !errors.Is(err, ErrCalibreLibraryNotFound) {
		return CalibreIdentity{}, err
	}
	stored := unknownCalibreKeyHash
	if known {
		stored = record.KeyHash
	}
	match := subtle.ConstantTimeCompare([]byte(calibreKeyHash(key)), []byte(stored)) == 1
	if !match || !known || record.Library.RevokedAt != nil {
		return CalibreIdentity{}, ErrInvalidCalibreCredential
	}
	return CalibreIdentity{OwnerID: record.OwnerID, Library: record.Library}, nil
}
