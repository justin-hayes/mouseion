package testutil

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"golang.org/x/crypto/argon2"
)

// Cheap argon2id parameters for test accounts. auth.VerifyPassword reads the
// parameters from the encoded hash, so a login against this hash runs the real
// verification path at a fraction of production's cost (64 MiB, three
// iterations), which dominated the integration suites' CPU time under -race.
const (
	cheapHashMemoryKiB  = 8
	cheapHashIterations = 1
	cheapHashLanes      = 1
	cheapHashKeyLength  = 32
)

// PasswordHash returns an argon2id hash of password in auth.HashPassword's
// encoding, with parameters too weak for anything but tests.
func PasswordHash(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // crypto/rand.Read never returns an error.
	key := argon2.IDKey([]byte(password), salt, cheapHashIterations, cheapHashMemoryKiB, cheapHashLanes, cheapHashKeyLength)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		cheapHashMemoryKiB, cheapHashIterations, cheapHashLanes,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}
