// Package gsm is the only code that talks to Google Secret Manager. The UI
// depends on the Client interface so it can run against the in-memory Fake.
package gsm

import (
	"context"
	"time"
)

// State is a secret version's state.
type State int

// Version states, as in Secret Manager.
const (
	StateEnabled State = iota + 1
	StateDisabled
	StateDestroyed
)

func (s State) String() string {
	switch s {
	case StateEnabled:
		return "enabled"
	case StateDisabled:
		return "disabled"
	case StateDestroyed:
		return "destroyed"
	default:
		return "unknown"
	}
}

// Version is one secret version. It never carries the value.
type Version struct {
	Number  int
	State   State
	Created time.Time
}

// Secret is one secret in one project, as shown in a grid cell.
type Secret struct {
	Name string
	// Latest is the highest enabled version, or nil if no version is enabled.
	Latest *Version
	// Err is set when the secret is listed but its versions could not be.
	Err error
}

// Client is the Secret Manager surface the app uses. Only Access returns
// secret values.
type Client interface {
	// ListSecrets returns every secret in project with its latest enabled
	// version. A per-secret failure is reported in Secret.Err; only a failure
	// to list the project itself is returned as an error.
	ListSecrets(ctx context.Context, project string) ([]Secret, error)

	// ListVersions returns every version of a secret, newest first.
	ListVersions(ctx context.Context, project, secret string) ([]Version, error)

	// Access returns the value of one version. Callers must not log it, put
	// it in errors, or keep it longer than needed.
	Access(ctx context.Context, project, secret string, version int) ([]byte, error)

	// CreateSecret creates an empty secret with automatic replication.
	CreateSecret(ctx context.Context, project, secret string) error

	// AddVersion adds value as a new, enabled version and returns it.
	AddVersion(ctx context.Context, project, secret string, value []byte) (Version, error)

	// DisableVersion disables one version.
	DisableVersion(ctx context.Context, project, secret string, version int) error
}
