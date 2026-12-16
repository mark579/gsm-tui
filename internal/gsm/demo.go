package gsm

import (
	"context"
	"fmt"
	"hash/crc32"
	"net"
	"strconv"
	"strings"
	"time"

	secretmanager "cloud.google.com/go/secretmanager/apiv1"
	pb "cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Demo runs the production client against a private in-memory gRPC server.
type Demo struct {
	*GCP
	server *grpc.Server
}

// NewDemo creates a fresh store. The only dialer goes directly to the in-process
// listener, with no name resolution, authentication or network fallback.
func NewDemo(ctx context.Context, now time.Time) (*Demo, error) {
	listener := bufconn.Listen(1 << 20)
	conn, err := grpc.NewClient("passthrough:///demo",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		return nil, err
	}
	client, err := secretmanager.NewClient(ctx, option.WithGRPCConn(conn), option.WithoutAuthentication(), option.WithTelemetryDisabled())
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	server := grpc.NewServer()
	pb.RegisterSecretManagerServiceServer(server, &demoService{store: demoStore(now)})
	go func() { _ = server.Serve(listener) }()
	return &Demo{GCP: &GCP{c: client}, server: server}, nil
}

// Close shuts down both sides of the demo connection.
func (d *Demo) Close() error {
	defer d.server.Stop()
	return d.GCP.Close()
}

func demoStore(now time.Time) *Fake {
	store := NewFake()
	version := func(days int, value string) FakeVersion {
		return FakeVersion{State: StateEnabled, Created: now.AddDate(0, 0, -days), Payload: []byte(value)}
	}
	for _, env := range []string{"dev", "staging", "prod"} {
		project := "demo-" + env
		store.Put(project, "api-key", version(35, "demo-old-"+env), version(3, "demo-current-"+env))
		store.Put(project, "shared-token", version(12, "demo-shared"))
		cfg := "ENV=" + env + "\nPORT=8080\n"
		if env != "prod" {
			cfg += "DEBUG=true\n"
		}
		store.Put(project, "app-config", version(7, cfg))
	}
	store.Put("demo-dev", "smtp-password", version(2, "demo-mail"))
	store.Put("demo-staging", "worker-token", version(9, "demo-worker"), FakeVersion{State: StateDisabled, Created: now.Add(-time.Hour)})
	store.Put("demo-prod", "worker-token", FakeVersion{State: StateDisabled, Created: now.AddDate(0, 0, -1)})
	return store
}

// demoService implements only the six RPCs and request shapes used by GCP.
type demoService struct {
	pb.UnimplementedSecretManagerServiceServer
	store *Fake
}

func demoResource(name string, parts int) (string, string, int, error) {
	p := strings.Split(name, "/")
	invalid := status.Error(codes.InvalidArgument, "invalid demo resource name")
	if len(p) != parts || p[0] != "projects" || !strings.HasPrefix(p[1], "demo-") {
		return "", "", 0, invalid
	}
	if parts == 2 {
		return p[1], "", 0, nil
	}
	if p[2] != "secrets" || p[3] == "" {
		return "", "", 0, invalid
	}
	if parts == 4 {
		return p[1], p[3], 0, nil
	}
	n, err := strconv.Atoi(p[5])
	if p[4] != "versions" || err != nil || n < 1 {
		return "", "", 0, invalid
	}
	return p[1], p[3], n, nil
}

func demoVersion(parent string, v Version) *pb.SecretVersion {
	return &pb.SecretVersion{
		Name: fmt.Sprintf("%s/versions/%d", parent, v.Number), CreateTime: timestamppb.New(v.Created),
		State: pb.SecretVersion_State(pb.SecretVersion_State_value[strings.ToUpper(v.State.String())]),
	}
}

func (d *demoService) ListSecrets(ctx context.Context, req *pb.ListSecretsRequest) (*pb.ListSecretsResponse, error) {
	project, _, _, err := demoResource(req.Parent, 2)
	if err != nil {
		return nil, err
	}
	ss, err := d.store.ListSecrets(ctx, project)
	if err != nil {
		return nil, err
	}
	out := &pb.ListSecretsResponse{}
	for _, s := range ss {
		out.Secrets = append(out.Secrets, &pb.Secret{Name: req.Parent + "/secrets/" + s.Name})
	}
	return out, nil
}

func (d *demoService) ListSecretVersions(ctx context.Context, req *pb.ListSecretVersionsRequest) (*pb.ListSecretVersionsResponse, error) {
	project, name, _, err := demoResource(req.Parent, 4)
	if err != nil {
		return nil, err
	}
	if req.Filter != "" && req.Filter != "state:ENABLED" {
		return nil, status.Error(codes.InvalidArgument, "unsupported demo filter")
	}
	vs, err := d.store.ListVersions(ctx, project, name)
	if err != nil {
		return nil, err
	}
	out := &pb.ListSecretVersionsResponse{}
	for _, v := range vs {
		if req.Filter == "" || v.State == StateEnabled {
			out.Versions = append(out.Versions, demoVersion(req.Parent, v))
		}
	}
	return out, nil
}

func (d *demoService) AccessSecretVersion(ctx context.Context, req *pb.AccessSecretVersionRequest) (*pb.AccessSecretVersionResponse, error) {
	project, name, n, err := demoResource(req.Name, 6)
	if err != nil {
		return nil, err
	}
	data, err := d.store.Access(ctx, project, name, n)
	if err != nil {
		return nil, err
	}
	crc := int64(crc32.Checksum(data, crc32.MakeTable(crc32.Castagnoli)))
	return &pb.AccessSecretVersionResponse{Name: req.Name, Payload: &pb.SecretPayload{Data: data, DataCrc32C: &crc}}, nil
}

func (d *demoService) CreateSecret(ctx context.Context, req *pb.CreateSecretRequest) (*pb.Secret, error) {
	project, _, _, err := demoResource(req.Parent, 2)
	if err != nil {
		return nil, err
	}
	if req.SecretId == "" || req.Secret.GetReplication().GetAutomatic() == nil {
		return nil, status.Error(codes.InvalidArgument, "expected secret ID and automatic replication")
	}
	if err := d.store.CreateSecret(ctx, project, req.SecretId); err != nil {
		return nil, err
	}
	return &pb.Secret{Name: req.Parent + "/secrets/" + req.SecretId, Replication: req.Secret.Replication}, nil
}

func (d *demoService) AddSecretVersion(ctx context.Context, req *pb.AddSecretVersionRequest) (*pb.SecretVersion, error) {
	project, name, _, err := demoResource(req.Parent, 4)
	if err != nil {
		return nil, err
	}
	data := req.Payload.GetData()
	if len(data) == 0 || len(data) > 65536 || req.Payload.DataCrc32C == nil || req.Payload.GetDataCrc32C() != int64(crc32.Checksum(data, crc32.MakeTable(crc32.Castagnoli))) {
		return nil, status.Error(codes.InvalidArgument, "invalid payload size or checksum")
	}
	v, err := d.store.AddVersion(ctx, project, name, data)
	if err != nil {
		return nil, err
	}
	return demoVersion(req.Parent, v), nil
}

func (d *demoService) DisableSecretVersion(ctx context.Context, req *pb.DisableSecretVersionRequest) (*pb.SecretVersion, error) {
	project, name, n, err := demoResource(req.Name, 6)
	if err != nil {
		return nil, err
	}
	if err := d.store.DisableVersion(ctx, project, name, n); err != nil {
		return nil, err
	}
	return &pb.SecretVersion{Name: req.Name, State: pb.SecretVersion_DISABLED}, nil
}
