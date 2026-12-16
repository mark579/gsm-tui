package gsm

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDemoRoundTrip(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent/demo.json")
	ctx := t.Context()
	start := func() *Demo {
		d, err := NewDemo(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := d.Close(); err != nil {
				t.Error(err)
			}
		})
		return d
	}
	d := start()
	ss, err := d.ListSecrets(ctx, "demo-staging")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range ss {
		if s.Name == "worker-token" && s.Latest != nil && s.Latest.Number == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("expected older enabled worker-token")
	}
	const project, name = "demo-prod", "smtp-password"
	data, err := d.Access(ctx, "demo-dev", name, 1)
	if err != nil || len(data) == 0 {
		t.Fatalf("read sample: %v", err)
	}
	if err := d.CreateSecret(ctx, project, name); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateSecret(ctx, project, name); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("duplicate: %v", err)
	}
	v, err := d.AddVersion(ctx, project, name, data)
	if err != nil || v.Number != 1 || v.State != StateEnabled {
		t.Fatalf("add: %v, %v", v, err)
	}
	got, err := d.Access(ctx, project, name, 1)
	if err != nil || string(got) != string(data) {
		t.Fatalf("round trip failed: %v", err)
	}
	if err := d.DisableVersion(ctx, project, name, 1); err != nil {
		t.Fatal(err)
	}
	vs, err := d.ListVersions(ctx, project, name)
	if err != nil || len(vs) != 1 || vs[0].State != StateDisabled {
		t.Fatalf("disable: %v, %v", vs, err)
	}
	if _, err := d.Access(ctx, project, name, 1); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("disabled: %v", err)
	}
	if _, err := start().ListVersions(ctx, project, name); status.Code(err) != codes.NotFound {
		t.Fatalf("fresh demo: %v", err)
	}
}
