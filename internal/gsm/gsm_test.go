package gsm

import (
	"context"
	"errors"
	"testing"
	"time"

	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var t1 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func pbVersion(name string, state secretmanagerpb.SecretVersion_State, created time.Time) *secretmanagerpb.SecretVersion {
	return &secretmanagerpb.SecretVersion{Name: name, State: state, CreateTime: timestamppb.New(created)}
}

func TestToVersions(t *testing.T) {
	t2 := t1.Add(24 * time.Hour)
	got, err := toVersions([]*secretmanagerpb.SecretVersion{
		pbVersion("projects/p/secrets/s/versions/9", secretmanagerpb.SecretVersion_DISABLED, t1),
		pbVersion("projects/p/secrets/s/versions/10", secretmanagerpb.SecretVersion_ENABLED, t2),
		pbVersion("projects/p/secrets/s/versions/2", secretmanagerpb.SecretVersion_DESTROYED, t1),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Numeric, not lexical: 10 sorts before 9.
	want := []Version{
		{Number: 10, State: StateEnabled, Created: t2},
		{Number: 9, State: StateDisabled, Created: t1},
		{Number: 2, State: StateDestroyed, Created: t1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("version %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	if _, err := toVersions([]*secretmanagerpb.SecretVersion{
		pbVersion("projects/p/secrets/s/versions/latest", secretmanagerpb.SecretVersion_ENABLED, t1),
	}); err == nil {
		t.Error("non-numeric version name accepted")
	}
}

func TestFakeListSecretsLatestEnabled(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	f.Put("p", "a",
		FakeVersion{State: StateEnabled, Created: t1},
		FakeVersion{State: StateEnabled, Created: t1.Add(time.Hour)},
		FakeVersion{State: StateDisabled, Created: t1.Add(2 * time.Hour)}, // v3 disabled
	)
	f.Put("p", "empty")
	f.Put("p", "denied", FakeVersion{State: StateEnabled})
	denied := status.Error(codes.PermissionDenied, "no")
	f.FailSecret("p", "denied", denied)

	got, err := f.ListSecrets(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Secret{}
	for _, s := range got {
		byName[s.Name] = s
	}
	if l := byName["a"].Latest; l == nil || l.Number != 2 {
		t.Errorf("a latest = %+v, want v2 (v3 is disabled)", l)
	}
	if byName["empty"].Latest != nil {
		t.Error("secret without versions has a latest")
	}
	if !errors.Is(byName["denied"].Err, denied) {
		t.Errorf("denied err = %v", byName["denied"].Err)
	}

	if empty, err := f.ListSecrets(ctx, "other"); err != nil || len(empty) != 0 {
		t.Errorf("unknown project = %v, %v; want empty, nil", empty, err)
	}
	f.FailProject("p", denied)
	if _, err := f.ListSecrets(ctx, "p"); !errors.Is(err, denied) {
		t.Errorf("err = %v, want %v", err, denied)
	}
}

func TestFakeListVersionsAndAccess(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	f.Put("p", "a",
		FakeVersion{State: StateEnabled, Payload: []byte("one")},
		FakeVersion{State: StateDisabled, Payload: []byte("two")},
	)

	vs, err := f.ListVersions(ctx, "p", "a")
	if err != nil || len(vs) != 2 || vs[0].Number != 2 || vs[0].State != StateDisabled {
		t.Fatalf("ListVersions = %+v, %v; want v2 disabled first", vs, err)
	}

	got, err := f.Access(ctx, "p", "a", 1)
	if err != nil || string(got) != "one" {
		t.Fatalf("Access v1 = %q, %v", got, err)
	}
	got[0] = 'X' // callers may zero what they get
	if again, _ := f.Access(ctx, "p", "a", 1); string(again) != "one" {
		t.Error("Access result aliases the fake's state")
	}

	codeOf := func(_ []byte, err error) codes.Code { return status.Code(err) }
	tests := []struct {
		name    string
		secret  string
		version int
		want    codes.Code
	}{
		{"disabled version", "a", 2, codes.FailedPrecondition},
		{"no such version", "a", 3, codes.NotFound},
		{"no such secret", "b", 1, codes.NotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := codeOf(f.Access(ctx, "p", tc.secret, tc.version)); got != tc.want {
				t.Errorf("code = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFakeWrites(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	f.Now = func() time.Time { return t1 }

	if _, err := f.AddVersion(ctx, "p", "new", []byte("x")); status.Code(err) != codes.NotFound {
		t.Fatalf("add to missing secret: %v, want NotFound", err)
	}
	if err := f.CreateSecret(ctx, "p", "new"); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateSecret(ctx, "p", "new"); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("second create: %v, want AlreadyExists", err)
	}

	value := []byte("v1")
	v, err := f.AddVersion(ctx, "p", "new", value)
	if err != nil || v.Number != 1 || v.State != StateEnabled || !v.Created.Equal(t1) {
		t.Fatalf("AddVersion = %+v, %v", v, err)
	}
	value[0] = 'X' // the fake must have copied it
	if got, _ := f.Access(ctx, "p", "new", 1); string(got) != "v1" {
		t.Errorf("stored value = %q", got)
	}
	if v, _ := f.AddVersion(ctx, "p", "new", []byte("v2")); v.Number != 2 {
		t.Errorf("second version = %d", v.Number)
	}

	if err := f.DisableVersion(ctx, "p", "new", 2); err != nil {
		t.Fatal(err)
	}
	secrets, _ := f.ListSecrets(ctx, "p")
	if secrets[0].Latest == nil || secrets[0].Latest.Number != 1 {
		t.Errorf("latest after disabling v2 = %+v, want v1", secrets[0].Latest)
	}
	if err := f.DisableVersion(ctx, "p", "new", 9); status.Code(err) != codes.NotFound {
		t.Errorf("disable missing version: %v", err)
	}
}

func TestStateString(t *testing.T) {
	for s, want := range map[State]string{StateEnabled: "enabled", StateDisabled: "disabled", StateDestroyed: "destroyed", 0: "unknown"} {
		if s.String() != want {
			t.Errorf("%d.String() = %s, want %s", s, s.String(), want)
		}
	}
}
