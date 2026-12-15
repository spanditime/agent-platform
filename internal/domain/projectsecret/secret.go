package projectsecret

import (
	"errors"
	"regexp"
	"time"
)

const (
	DefaultEnvironment = "default"
	PurposeTestStep    = "test-step"
	PurposeAgent       = "agent-runtime"
	DefaultGrantTTL    = 60 * time.Second
	MaxGrantTTL        = 300 * time.Second
	BackendLocal       = "local"
	BackendVault       = "vault"
)

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func ValidateName(name string) error {
	if !namePattern.MatchString(name) {
		return errors.New("invalid secret name")
	}
	return nil
}

func NormalizeEnvironment(environment string) (string, error) {
	if environment == "" {
		return DefaultEnvironment, nil
	}
	if !namePattern.MatchString(environment) {
		return "", errors.New("invalid secret environment")
	}
	return environment, nil
}

func ValidPurpose(purpose string) bool {
	return purpose == PurposeTestStep || purpose == PurposeAgent
}

func BackendAllowed(backend string) bool {
	return backend == BackendLocal || backend == BackendVault
}

// GrantTTL returns a bounded short-lived grant duration. Non-positive values
// use the default; values above the maximum are clamped to the approved limit.
func GrantTTL(seconds int) time.Duration {
	if seconds <= 0 {
		return DefaultGrantTTL
	}
	ttl := time.Duration(seconds) * time.Second
	if ttl > MaxGrantTTL {
		return MaxGrantTTL
	}
	return ttl
}
