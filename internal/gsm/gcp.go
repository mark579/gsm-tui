package gsm

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"path"
	"sort"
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
	versions, err := g.listVersions(ctx, project, secret, "state:ENABLED")
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, nil
	}
	return &versions[0], nil
}

// ListVersions implements Client.
func (g *GCP) ListVersions(ctx context.Context, project, secret string) ([]Version, error) {
	return g.listVersions(ctx, project, secret, "")
}

// listVersions lists versions matching filter, sorted by number, highest
// first. Among enabled versions the highest number is what Secret Manager
// resolves "latest" to.
func (g *GCP) listVersions(ctx context.Context, project, secret, filter string) ([]Version, error) {
	it := g.c.ListSecretVersions(ctx, &secretmanagerpb.ListSecretVersionsRequest{
		Parent: secretName(project, secret),
		Filter: filter,
	})
	var pbs []*secretmanagerpb.SecretVersion
	for {
		v, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("list versions of %s in %s: %w", secret, project, err)
		}
		pbs = append(pbs, v)
	}
	return toVersions(pbs)
}

// Access implements Client. It verifies the payload checksum when Secret
// Manager provides one.
func (g *GCP) Access(ctx context.Context, project, secret string, version int) ([]byte, error) {
	resp, err := g.c.AccessSecretVersion(ctx, &secretmanagerpb.AccessSecretVersionRequest{
		Name: fmt.Sprintf("%s/versions/%d", secretName(project, secret), version),
	})
	if err != nil {
		return nil, fmt.Errorf("read %s v%d in %s: %w", secret, version, project, err)
	}
	data := resp.GetPayload().GetData()
	if want := resp.GetPayload().DataCrc32C; want != nil {
		if got := int64(crc32.Checksum(data, crc32.MakeTable(crc32.Castagnoli))); got != *want {
			return nil, fmt.Errorf("read %s v%d in %s: payload checksum mismatch", secret, version, project)
		}
	}
	return data, nil
}

func secretName(project, secret string) string {
	return "projects/" + project + "/secrets/" + secret
}

// toVersions converts API versions, sorted by number, highest first.
func toVersions(pbs []*secretmanagerpb.SecretVersion) ([]Version, error) {
	out := make([]Version, 0, len(pbs))
	for _, v := range pbs {
		n, err := strconv.Atoi(path.Base(v.GetName()))
		if err != nil {
			return nil, fmt.Errorf("unexpected version name %q", v.GetName())
		}
		out = append(out, Version{Number: n, State: toState(v.GetState()), Created: v.GetCreateTime().AsTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number > out[j].Number })
	return out, nil
}

func toState(s secretmanagerpb.SecretVersion_State) State {
	switch s {
	case secretmanagerpb.SecretVersion_ENABLED:
		return StateEnabled
	case secretmanagerpb.SecretVersion_DISABLED:
		return StateDisabled
	case secretmanagerpb.SecretVersion_DESTROYED:
		return StateDestroyed
	default:
		return 0
	}
}
