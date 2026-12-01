// Package deploysecret validates the deployment's MOUSEION_SECRET.
//
// MOUSEION_SECRET once keyed the AES-256-GCM encryption of OPDS passwords. That
// feature is retired (ADR 0147) and nothing is encrypted with the secret now,
// but startup still requires a strong one so existing deployments need no
// configuration change and a later use of it starts from a sound value. The
// check concerns deployment configuration rather than storage, so it lives in a
// leaf package that server startup and the web app may import (ADR 0091 §6).
package deploysecret

import (
	"errors"
	"strings"
)

// ErrSecretRequired reports a missing or whitespace-only MOUSEION_SECRET.
var ErrSecretRequired = errors.New("deploysecret: MOUSEION_SECRET is required")

// ErrSecretWeak reports a MOUSEION_SECRET shorter than 32 bytes.
var ErrSecretWeak = errors.New("deploysecret: MOUSEION_SECRET must be at least 32 bytes")

// ValidateSecret rejects a missing or weak MOUSEION_SECRET.
func ValidateSecret(secret string) error {
	if strings.TrimSpace(secret) == "" {
		return ErrSecretRequired
	}
	if len(secret) < 32 {
		return ErrSecretWeak
	}
	return nil
}
