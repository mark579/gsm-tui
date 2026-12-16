package gsm

import (
	"context"
	"errors"
	"testing"
	"time"

	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func pbVersion(name string, created time.Time) *secretmanagerpb.SecretVersion {
	return &secretmanagerpb.SecretVersion{Name: name, CreateTime: timestamppb.New(created)}
}

func TestHighest(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := t1.Add(24 * time.Hour)
	tests := []struct {
		name     string
		versions []*secretmanagerpb.SecretVersion
		want     *Version
		wantErr  bool
	}{
		{name: "empty", want: nil},
		{
			// Numeric, not lexical: 10 beats 9. Order of the list doesn't matter.
			name: "numeric max",
			versions: []*secretmanagerpb.SecretVersion{
				pbVersion("projects/p/secrets/s/versions/9", t1),
				pbVersion("projects/p/secrets/s/versions/10", t2),
				pbVersion("projects/p/secrets/s/versions/2", t1),
			},
			want: &Version{Number: 10, Created: t2},
		},
		{
			name:     "bad name",
			versions: []*secretmanagerpb.SecretVersion{pbVersion("projects/p/secrets/s/versions/latest", t1)},
			wantErr:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := highest(tc.versions)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("got %+v, want nil", got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFake(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	f.Put("p", Secret{Name: "a", Latest: &Version{Number: 1}})
	f.Put("p", Secret{Name: "a", Latest: &Version{Number: 2}}) // replaces
	f.Put("p", Secret{Name: "b"})

	got, err := f.ListSecrets(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Latest.Number != 2 {
		t.Fatalf("got %+v, want a@v2 and b", got)
	}

	got[0].Name = "changed"
	again, _ := f.ListSecrets(ctx, "p")
	if again[0].Name != "a" {
		t.Error("ListSecrets result aliases the fake's state")
	}

	if empty, err := f.ListSecrets(ctx, "other"); err != nil || len(empty) != 0 {
		t.Errorf("unknown project = %v, %v; want empty, nil", empty, err)
	}

	denied := errors.New("denied")
	f.FailProject("p", denied)
	if _, err := f.ListSecrets(ctx, "p"); !errors.Is(err, denied) {
		t.Errorf("err = %v, want %v", err, denied)
	}
}
