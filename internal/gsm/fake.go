package gsm

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// FakeVersion is one version in a Fake secret.
type FakeVersion struct {
	State   State
	Created time.Time
	Payload []byte
}

// Fake is an in-memory Client for tests and local development. It reports
// errors with the same gRPC codes as Secret Manager.
type Fake struct {
	mu          sync.Mutex
	secrets     map[string]map[string][]FakeVersion // project → secret → versions, v1 first
	projectErrs map[string]error
	secretErrs  map[string]map[string]error
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{
		secrets:     map[string]map[string][]FakeVersion{},
		projectErrs: map[string]error{},
		secretErrs:  map[string]map[string]error{},
	}
}

// Put creates or replaces a secret. versions[0] becomes v1. A secret with no
// versions exists but has nothing to read.
func (f *Fake) Put(project, secret string, versions ...FakeVersion) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.secrets[project] == nil {
		f.secrets[project] = map[string][]FakeVersion{}
	}
	f.secrets[project][secret] = append([]FakeVersion(nil), versions...)
}

// FailProject makes every call for project return err.
func (f *Fake) FailProject(project string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projectErrs[project] = err
}

// FailSecret makes version listing and access for one secret return err; it
// still appears in ListSecrets, with Secret.Err set.
func (f *Fake) FailSecret(project, secret string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.secretErrs[project] == nil {
		f.secretErrs[project] = map[string]error{}
	}
	f.secretErrs[project][secret] = err
}

// ListSecrets implements Client.
func (f *Fake) ListSecrets(_ context.Context, project string) ([]Secret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.projectErrs[project]; err != nil {
		return nil, err
	}
	out := make([]Secret, 0, len(f.secrets[project]))
	for name, versions := range f.secrets[project] {
		s := Secret{Name: name, Err: f.secretErrs[project][name]}
		if s.Err == nil {
			for i, v := range slices.Backward(versions) {
				if v.State == StateEnabled {
					s.Latest = &Version{Number: i + 1, State: StateEnabled, Created: v.Created}
					break
				}
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// ListVersions implements Client.
func (f *Fake) ListVersions(_ context.Context, project, secret string) ([]Version, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	versions, err := f.lookup(project, secret)
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(versions))
	for i, v := range slices.Backward(versions) {
		out = append(out, Version{Number: i + 1, State: v.State, Created: v.Created})
	}
	return out, nil
}

// Access implements Client. Like Secret Manager, only enabled versions can be
// read. It returns a copy, so callers may zero it.
func (f *Fake) Access(_ context.Context, project, secret string, version int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	versions, err := f.lookup(project, secret)
	if err != nil {
		return nil, err
	}
	if version < 1 || version > len(versions) {
		return nil, status.Errorf(codes.NotFound, "%s v%d not found", secret, version)
	}
	v := versions[version-1]
	if v.State != StateEnabled {
		return nil, status.Errorf(codes.FailedPrecondition, "%s v%d is %s", secret, version, v.State)
	}
	return append([]byte(nil), v.Payload...), nil
}

func (f *Fake) lookup(project, secret string) ([]FakeVersion, error) {
	if err := f.projectErrs[project]; err != nil {
		return nil, err
	}
	if err := f.secretErrs[project][secret]; err != nil {
		return nil, err
	}
	versions, ok := f.secrets[project][secret]
	if !ok {
		return nil, status.Error(codes.NotFound, fmt.Sprintf("secret %s not found in %s", secret, project))
	}
	return versions, nil
}
