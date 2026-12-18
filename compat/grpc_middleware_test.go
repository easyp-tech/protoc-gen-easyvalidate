package compat_test

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/validator"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	oraclev1 "github.com/easyp-tech/protoc-gen-easyvalidate/compat/gen/oracle/v1"
)

type oracleServer interface {
	Submit(context.Context, *oraclev1.OraclePayload) (*oraclev1.OraclePing, error)
	Ping(context.Context, *oraclev1.OraclePing) (*oraclev1.OraclePing, error)
	StreamSubmit(grpc.ServerStream) error
}

type testOracleServer struct {
	submitCalls int
	pingCalls   int
	streamCalls int
}

func (s *testOracleServer) Submit(_ context.Context, _ *oraclev1.OraclePayload) (*oraclev1.OraclePing, error) {
	s.submitCalls++
	return &oraclev1.OraclePing{Msg: "ok"}, nil
}

func (s *testOracleServer) Ping(_ context.Context, in *oraclev1.OraclePing) (*oraclev1.OraclePing, error) {
	s.pingCalls++
	return in, nil
}

func (s *testOracleServer) StreamSubmit(stream grpc.ServerStream) error {
	var req oraclev1.OraclePayload
	if err := stream.RecvMsg(&req); err != nil {
		return err
	}
	s.streamCalls++
	return stream.SendMsg(&oraclev1.OraclePing{Msg: "stream-ok"})
}

var oracleServiceDesc = grpc.ServiceDesc{
	ServiceName: "oracle.v1.OracleService",
	HandlerType: (*oracleServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Submit",
			Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
				in := new(oraclev1.OraclePayload)
				if err := dec(in); err != nil {
					return nil, err
				}
				if interceptor == nil {
					return srv.(oracleServer).Submit(ctx, in)
				}
				info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/oracle.v1.OracleService/Submit"}
				return interceptor(ctx, in, info, func(ctx context.Context, req any) (any, error) {
					return srv.(oracleServer).Submit(ctx, req.(*oraclev1.OraclePayload))
				})
			},
		},
		{
			MethodName: "Ping",
			Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
				in := new(oraclev1.OraclePing)
				if err := dec(in); err != nil {
					return nil, err
				}
				if interceptor == nil {
					return srv.(oracleServer).Ping(ctx, in)
				}
				info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/oracle.v1.OracleService/Ping"}
				return interceptor(ctx, in, info, func(ctx context.Context, req any) (any, error) {
					return srv.(oracleServer).Ping(ctx, req.(*oraclev1.OraclePing))
				})
			},
		},
	},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "StreamSubmit",
			ClientStreams: true,
			Handler: func(srv any, stream grpc.ServerStream) error {
				return srv.(oracleServer).StreamSubmit(stream)
			},
		},
	},
	Metadata: "oracle/v1/oracle.proto",
}

func startBufconnServer(t *testing.T, opts ...validator.Option) (*grpc.ClientConn, *testOracleServer) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := &testOracleServer{}
	gs := grpc.NewServer(
		grpc.UnaryInterceptor(validator.UnaryServerInterceptor(opts...)),
		grpc.StreamInterceptor(validator.StreamServerInterceptor(opts...)),
	)
	gs.RegisterService(&oracleServiceDesc, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() {
		gs.Stop()
		_ = lis.Close()
	})

	// Use passthrough:/// so grpc-go never stalls on VPN DNS resolution.
	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, srv
}

func validOraclePayload() *oraclev1.OraclePayload {
	return &oraclev1.OraclePayload{
		Id:       "550e8400-e29b-41d4-a716-446655440000",
		Email:    "alice@easyp.tech",
		MinVal:   10,
		MaxVal:   20,
		Ratio:    0.5,
		Priority: oraclev1.Priority_PRIORITY_HIGH,
		Target:   &oraclev1.OraclePayload_Host{Host: "api.easyp.tech"},
	}
}

func TestGRPCMiddlewareValidatorFailFastAndStream(t *testing.T) {
	conn, srv := startBufconnServer(t, validator.WithFailFast())
	ctx := context.Background()

	// 1. Valid unary request passes interceptor and reaches handler.
	var resp oraclev1.OraclePing
	if err := conn.Invoke(ctx, "/oracle.v1.OracleService/Submit", validOraclePayload(), &resp); err != nil {
		t.Fatalf("valid Submit failed: %v", err)
	}
	if srv.submitCalls != 1 || resp.GetMsg() != "ok" {
		t.Fatalf("expected handler called once, got calls=%d msg=%q", srv.submitCalls, resp.GetMsg())
	}

	// 2. Empty-rule message (emit_empty=true) works uniformly with grpc_validator.
	var pingResp oraclev1.OraclePing
	if err := conn.Invoke(ctx, "/oracle.v1.OracleService/Ping", &oraclev1.OraclePing{Msg: "hi"}, &pingResp); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if srv.pingCalls != 1 {
		t.Fatalf("expected Ping handler called once, got %d", srv.pingCalls)
	}

	// 3. Invalid unary request fails with InvalidArgument before reaching handler (fail-fast).
	bad := &oraclev1.OraclePayload{Id: "bad", Email: "nope"}
	err := conn.Invoke(ctx, "/oracle.v1.OracleService/Submit", bad, &resp)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if srv.submitCalls != 1 {
		t.Fatalf("invalid request must not reach handler, submitCalls=%d", srv.submitCalls)
	}

	// 4. Stream interceptor rejects invalid message with InvalidArgument and accepts valid.
	cs, err := conn.NewStream(ctx, &oracleServiceDesc.Streams[0], "/oracle.v1.OracleService/StreamSubmit")
	if err != nil {
		t.Fatalf("NewStream: %v", err)
	}
	if err := cs.SendMsg(bad); err != nil {
		t.Fatalf("SendMsg(bad): %v", err)
	}
	_ = cs.CloseSend()
	var sResp oraclev1.OraclePing
	if err := cs.RecvMsg(&sResp); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected stream InvalidArgument, got %v", err)
	}
	if srv.streamCalls != 0 {
		t.Fatalf("invalid stream request must not reach handler")
	}

	cs2, err := conn.NewStream(ctx, &oracleServiceDesc.Streams[0], "/oracle.v1.OracleService/StreamSubmit")
	if err != nil {
		t.Fatalf("NewStream(valid): %v", err)
	}
	if err := cs2.SendMsg(validOraclePayload()); err != nil {
		t.Fatalf("SendMsg(valid): %v", err)
	}
	_ = cs2.CloseSend()
	if err := cs2.RecvMsg(&sResp); err != nil {
		t.Fatalf("valid stream failed: %v", err)
	}
	if srv.streamCalls != 1 || sResp.GetMsg() != "stream-ok" {
		t.Fatalf("expected stream handler called once, got calls=%d msg=%q", srv.streamCalls, sResp.GetMsg())
	}
}

func TestGRPCMiddlewareValidatorCollectAll(t *testing.T) {
	conn, _ := startBufconnServer(t)
	ctx := context.Background()

	bad := &oraclev1.OraclePayload{Id: "bad", Email: "nope"}
	var resp oraclev1.OraclePing
	err := conn.Invoke(ctx, "/oracle.v1.OracleService/Submit", bad, &resp)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	msg := status.Convert(err).Message()
	// Collect-all ValidateAll() reports multiple violations (id, email, target, priority, ...).
	if !strings.Contains(msg, "VAL_STRING_UUID") || !strings.Contains(msg, "VAL_STRING_EMAIL") {
		t.Fatalf("expected collect-all error with multiple codes, got: %s", msg)
	}
}
