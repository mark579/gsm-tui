package gsm

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"

	secretmanager "cloud.google.com/go/secretmanager/apiv1"
	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"golang.org/x/sync/errgroup"
	"google.golang.org/api/iterator"
)

// versionListConcurrency bounds parallel version-list calls per project.
const versionListConcurrency = 8

// GCP is the real Client, authenticated with Application Default Credentials.
type GCP struct {
	c *secretmanager.Client
}

// NewGCP connects using the caller's Application Default Credentials.
func NewGCP(ctx context.Context) (*GCP, error) {
	c, err := secretmanager.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect to Secret Manager: %w", err)
	}
	return &GCP{c: c}, nil
}

// Close releases the underlying connection.
func (g *GCP) Close() error { return g.c.Close() }

func (g *GCP) ListSecrets(ctx context.Context, project string) ([]Secret, error) {
	var secrets []Secret
	it := g.c.ListSecrets(ctx, &secretmanagerpb.ListSecretsRequest{Parent: "projects/" + project})
	for {
		s, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, err
		}
		secrets = append(secrets, Secret{Name: path.Base(s.GetName())})
	}

	// The secret list does not carry versions, so each secret needs its own
	// call. Failures stay on the secret so the rest of the column renders.
	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(versionListConcurrency)
	for i := range secrets {
		grp.Go(func() error {
			secrets[i].Latest, secrets[i].Err = g.latestEnabled(gctx, project, secrets[i].Name)
			return nil
		})
	}
	_ = grp.Wait()
	return secrets, nil
}

func (g *GCP) latestEnabled(ctx context.Context, project, secret string) (*Version, error) {
	it := g.c.ListSecretVersions(ctx, &secretmanagerpb.ListSecretVersionsRequest{
		Parent: "projects/" + project + "/secrets/" + secret,
		Filter: "state:ENABLED",
	})
	var latest *Version
	for {
		v, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return latest, nil
		}
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(path.Base(v.GetName()))
		if err != nil {
			return nil, fmt.Errorf("unexpected version name %q", v.GetName())
		}
		// "latest" is the highest enabled version number.
		if latest == nil || n > latest.Number {
			latest = &Version{Number: n, Created: v.GetCreateTime().AsTime()}
		}
	}
}
