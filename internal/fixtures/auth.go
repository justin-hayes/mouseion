package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"context"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

type AuthStore struct {
	mu       sync.Mutex
	user     domain.User
	hash     string
	sessions map[string]domain.User
}

// passwordHash is Password hashed with argon2id at test-only parameters
// (8 KiB, one iteration, one lane; see testutil.PasswordHash). auth.VerifyPassword
// reads the parameters from the hash, so fixture logins exercise the real
// verification without production's 64 MiB cost on every store and login.
const passwordHash = "$argon2id$v=19$m=8,t=1,p=1$uDljBP1D0P1q8PfIFXyipw$J4afz7kn7spDJtt5KmLtCBZv/IjkvHTUXdvjb+w9M6I" //nolint:gosec // G101: the published fixture password's test-only hash, not a credential.

func NewAuthStore() *AuthStore {
	return &AuthStore{user: domain.User{ID: OwnerID, Username: Username}, hash: passwordHash, sessions: map[string]domain.User{}}
}

func (s *AuthStore) HasUsers(context.Context) (bool, error) { return true, nil }

func (s *AuthStore) CreateFirstUserAndSession(context.Context, string, string, string, time.Time) (domain.User, bool, error) {
	return s.user, false, nil
}

func (s *AuthStore) GetUserByUsername(_ context.Context, u string) (domain.User, string, error) {
	if u == Username {
		return s.user, s.hash, nil
	}
	return domain.User{}, "", errNotFound
}

func (s *AuthStore) CreateSession(_ context.Context, _ string, token string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[token] = s.user
	return nil
}

func (s *AuthStore) GetSession(_ context.Context, token string) (domain.User, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.sessions[token]
	if !ok {
		return domain.User{}, time.Time{}, errNotFound
	}
	return u, time.Now().Add(time.Hour), nil
}

func (s *AuthStore) DeleteSession(context.Context, string) error { return nil }

func (s *AuthStore) DeleteUserSessions(context.Context, string) error { return nil }
