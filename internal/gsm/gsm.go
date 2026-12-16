// Package gsm is the only code that talks to Google Secret Manager. The UI
// depends on the Client interface so it can run against the in-memory Fake.
package gsm

import (
	"context"
	"time"
)

// Version is one secret version.
type Version struct {
	Number  int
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

// Client is the Secret Manager surface the app uses. It never returns
// secret values from list calls.
type Client interface {
	// ListSecrets returns every secret in project with its latest enabled
	// version. A per-secret failure is reported in Secret.Err; only a failure
	// to list the project itself is returned as an error.
	ListSecrets(ctx context.Context, project string) ([]Secret, error)
}
