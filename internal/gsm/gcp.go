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

// ListSecrets implements Client. The secret list does not carry versions, so
// it makes one version-list call per secret, at most versionListConcurrency
// at a time.
func (g *GCP) ListSecrets(ctx context.Context, project string) ([]Secret, error) {
	var secrets []Secret
	it := g.c.ListSecrets(ctx, &secretmanagerpb.ListSecretsRequest{Parent: "projects/" + project})
	for {
		s, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("list secrets in %s: %w", project, err)
		}
		secrets = append(secrets, Secret{Name: path.Base(s.GetName())})
	}

	// Failures stay on the secret so the rest of the column renders.
	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(versionListConcurrency)
	for i := range secrets {
		grp.Go(func() error {
			secrets[i].Latest, secrets[i].Err = g.latestEnabled(gctx, project, secrets[i].Name)
			return nil
		})
	}
	_ = grp.Wait() // every goroutine returns nil; errors are per secret
	return secrets, nil
}

func (g *GCP) latestEnabled(ctx context.Context, project, secret string) (*Version, error) {
	it := g.c.ListSecretVersions(ctx, &secretmanagerpb.ListSecretVersionsRequest{
		Parent: "projects/" + project + "/secrets/" + secret,
		Filter: "state:ENABLED",
	})
	var versions []*secretmanagerpb.SecretVersion
	for {
		v, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("list versions of %s in %s: %w", secret, project, err)
		}
		versions = append(versions, v)
	}
	return highest(versions)
}

// highest returns the version with the largest number, which is what
// Secret Manager resolves "latest" to among enabled versions. It returns nil
// for an empty list.
func highest(versions []*secretmanagerpb.SecretVersion) (*Version, error) {
	var latest *Version
	for _, v := range versions {
		n, err := strconv.Atoi(path.Base(v.GetName()))
		if err != nil {
			return nil, fmt.Errorf("unexpected version name %q", v.GetName())
		}
		if latest == nil || n > latest.Number {
			latest = &Version{Number: n, Created: v.GetCreateTime().AsTime()}
		}
	}
	return latest, nil
}
