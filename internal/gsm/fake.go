package gsm

import (
	"context"
	"sync"
)

// Fake is an in-memory Client for tests and local development.
type Fake struct {
	mu       sync.Mutex
	projects map[string][]Secret
	errs     map[string]error
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{projects: map[string][]Secret{}, errs: map[string]error{}}
}

// Put adds or replaces a secret in project.
func (f *Fake) Put(project string, s Secret) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.projects[project]
	for i := range list {
		if list[i].Name == s.Name {
			list[i] = s
			return
		}
	}
	f.projects[project] = append(list, s)
}

// FailProject makes every list of project return err.
func (f *Fake) FailProject(project string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[project] = err
}

// ListSecrets implements Client. It returns a copy, so callers can't change
// the fake's state.
func (f *Fake) ListSecrets(_ context.Context, project string) ([]Secret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.errs[project]; err != nil {
		return nil, err
	}
	return append([]Secret(nil), f.projects[project]...), nil
}
