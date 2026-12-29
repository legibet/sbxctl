package cli

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/legibet/sbxctl/internal/daemon"
	"github.com/legibet/sbxctl/internal/sbx"
)

type fakeDaemon struct {
	daemon.UnimplementedStartedServiceServer
	versionCalls         atomic.Int32
	urlTestCalls         atomic.Int32
	subscribeStatus      func(grpc.ServerStreamingServer[daemon.Status]) error
	subscribeGroups      func(grpc.ServerStreamingServer[daemon.Groups]) error
	subscribeOutbounds   func(grpc.ServerStreamingServer[daemon.OutboundList]) error
	subscribeConnections func(grpc.ServerStreamingServer[daemon.ConnectionEvents]) error
	subscribeLog         func(grpc.ServerStreamingServer[daemon.Log]) error
	urlTest              func(context.Context, *daemon.URLTestRequest) error
}

func (f *fakeDaemon) GetVersion(context.Context, *emptypb.Empty) (*daemon.Version, error) {
	f.versionCalls.Add(1)
	return &daemon.Version{Version: "1.14.0", ApiVersion: sbx.MinAPIVersion}, nil
}

func (*fakeDaemon) GetStartedAt(context.Context, *emptypb.Empty) (*daemon.StartedAt, error) {
	return &daemon.StartedAt{StartedAt: time.Now().Add(-time.Minute).UnixMilli()}, nil
}

func (*fakeDaemon) GetDeprecatedWarnings(context.Context, *emptypb.Empty) (*daemon.DeprecatedWarnings, error) {
	return &daemon.DeprecatedWarnings{}, nil
}

func (*fakeDaemon) GetClashModeStatus(context.Context, *emptypb.Empty) (*daemon.ClashModeStatus, error) {
	return &daemon.ClashModeStatus{CurrentMode: "rule", ModeList: []string{"rule", "global"}}, nil
}

func (*fakeDaemon) GetDefaultLogLevel(context.Context, *emptypb.Empty) (*daemon.DefaultLogLevel, error) {
	return &daemon.DefaultLogLevel{Level: daemon.LogLevel(sbx.LevelInfo)}, nil
}

func (f *fakeDaemon) SubscribeStatus(_ *daemon.SubscribeStatusRequest, stream grpc.ServerStreamingServer[daemon.Status]) error {
	if f.subscribeStatus != nil {
		return f.subscribeStatus(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (f *fakeDaemon) SubscribeGroups(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.Groups]) error {
	if f.subscribeGroups != nil {
		return f.subscribeGroups(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (f *fakeDaemon) SubscribeOutbounds(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.OutboundList]) error {
	if f.subscribeOutbounds != nil {
		return f.subscribeOutbounds(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (f *fakeDaemon) SubscribeConnections(_ *daemon.SubscribeConnectionsRequest, stream grpc.ServerStreamingServer[daemon.ConnectionEvents]) error {
	if f.subscribeConnections != nil {
		return f.subscribeConnections(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (f *fakeDaemon) SubscribeLog(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.Log]) error {
	if f.subscribeLog != nil {
		return f.subscribeLog(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (f *fakeDaemon) URLTest(ctx context.Context, req *daemon.URLTestRequest) (*emptypb.Empty, error) {
	f.urlTestCalls.Add(1)
	if f.urlTest != nil {
		if err := f.urlTest(ctx, req); err != nil {
			return nil, err
		}
	}
	return &emptypb.Empty{}, nil
}

func startFakeServer(t *testing.T, svc daemon.StartedServiceServer) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	daemon.RegisterStartedServiceServer(server, svc)
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
	})
	return "http://" + listener.Addr().String()
}

func executeCLI(ctx context.Context, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	root := newRootCommand()
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	return stdout.String(), err
}

func TestInvalidTimeoutReturnsUsageError(t *testing.T) {
	svc := &fakeDaemon{}
	url := startFakeServer(t, svc)
	for _, timeout := range []string{"0s", "-1s"} {
		_, err := executeCLI(t.Context(), "--url", url, "--timeout", timeout, "status")
		if _, ok := errors.AsType[*UsageError](err); !ok {
			t.Fatalf("--timeout %s: error = %v (%T), want *UsageError", timeout, err, err)
		}
	}
	if calls := svc.versionCalls.Load(); calls != 0 {
		t.Fatalf("GetVersion calls = %d, want 0 (should fail before dialing)", calls)
	}
}

func TestOneShotStreamTimeout(t *testing.T) {
	url := startFakeServer(t, &fakeDaemon{})
	commands := [][]string{
		{"status"},
		{"groups"},
		{"groups", "show", "proxy"},
		{"outbounds"},
		{"connections"},
		{"connections", "show", "abc"},
		{"connections", "close", "abc"},
		{"logs"},
	}
	for _, sub := range commands {
		t.Run(strings.Join(sub, " "), func(t *testing.T) {
			args := append([]string{"--url", url, "--timeout", "40ms"}, sub...)
			_, err := executeCLI(t.Context(), args...)
			if sbx.KindOf(err) != sbx.KindTimeout {
				t.Fatalf("KindOf(err) = %v, want %v; err = %v", sbx.KindOf(err), sbx.KindTimeout, err)
			}
		})
	}
}

func TestTestWaitTimeouts(t *testing.T) {
	t.Run("initial snapshot stalls", func(t *testing.T) {
		for _, stallGroups := range []bool{true, false} {
			svc := &fakeDaemon{}
			if stallGroups {
				svc.subscribeOutbounds = func(stream grpc.ServerStreamingServer[daemon.OutboundList]) error {
					if err := stream.Send(&daemon.OutboundList{Outbounds: []*daemon.GroupItem{{Tag: "proxy", Type: "direct"}}}); err != nil {
						return err
					}
					<-stream.Context().Done()
					return stream.Context().Err()
				}
			} else {
				svc.subscribeGroups = func(stream grpc.ServerStreamingServer[daemon.Groups]) error {
					if err := stream.Send(&daemon.Groups{}); err != nil {
						return err
					}
					<-stream.Context().Done()
					return stream.Context().Err()
				}
			}
			url := startFakeServer(t, svc)
			_, err := executeCLI(t.Context(), "--url", url, "--timeout", "40ms", "test", "--wait", "500ms", "proxy")
			if sbx.KindOf(err) != sbx.KindTimeout {
				t.Fatalf("stallGroups=%v: KindOf(err) = %v, want timeout; err = %v", stallGroups, sbx.KindOf(err), err)
			}
			if svc.urlTestCalls.Load() != 0 {
				t.Fatalf("stallGroups=%v: URLTest called despite stalled snapshot", stallGroups)
			}
		}
	})

	t.Run("wait outlives timeout after snapshots", func(t *testing.T) {
		triggered := make(chan struct{})
		initialTime := time.Now().Add(-time.Minute).Unix()
		svc := &fakeDaemon{
			subscribeGroups: func(stream grpc.ServerStreamingServer[daemon.Groups]) error {
				if err := stream.Send(&daemon.Groups{}); err != nil {
					return err
				}
				<-stream.Context().Done()
				return stream.Context().Err()
			},
			subscribeOutbounds: func(stream grpc.ServerStreamingServer[daemon.OutboundList]) error {
				if err := stream.Send(&daemon.OutboundList{
					Outbounds: []*daemon.GroupItem{{Tag: "proxy", Type: "direct", UrlTestTime: initialTime, UrlTestDelay: 10}},
				}); err != nil {
					return err
				}
				select {
				case <-triggered:
				case <-stream.Context().Done():
					return stream.Context().Err()
				}
				select {
				case <-time.After(80 * time.Millisecond):
				case <-stream.Context().Done():
					return stream.Context().Err()
				}
				if err := stream.Send(&daemon.OutboundList{
					Outbounds: []*daemon.GroupItem{{Tag: "proxy", Type: "direct", UrlTestTime: time.Now().Unix(), UrlTestDelay: 42}},
				}); err != nil {
					return err
				}
				<-stream.Context().Done()
				return stream.Context().Err()
			},
			urlTest: func(context.Context, *daemon.URLTestRequest) error {
				close(triggered)
				return nil
			},
		}
		url := startFakeServer(t, svc)
		stdout, err := executeCLI(t.Context(), "--url", url, "--timeout", "40ms", "test", "--wait", "500ms", "proxy")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(stdout, "42ms") {
			t.Fatalf("stdout = %q, want 42ms result", stdout)
		}
	})
}

func streamTwoFrames[T any](stream grpc.ServerStreamingServer[T], first, second *T, secondSent chan struct{}) error {
	if err := stream.Send(first); err != nil {
		return err
	}
	select {
	case <-time.After(80 * time.Millisecond):
	case <-stream.Context().Done():
		return stream.Context().Err()
	}
	if err := stream.Send(second); err != nil {
		return err
	}
	close(secondSent)
	<-stream.Context().Done()
	return stream.Context().Err()
}

func TestStreamingCommandsOutliveTimeout(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		setup func(*fakeDaemon, chan struct{})
	}{
		{
			name: "status --watch",
			args: []string{"status", "--watch", "--interval", "10ms"},
			setup: func(svc *fakeDaemon, done chan struct{}) {
				svc.subscribeStatus = func(s grpc.ServerStreamingServer[daemon.Status]) error {
					return streamTwoFrames(s, &daemon.Status{Goroutines: 10}, &daemon.Status{Goroutines: 11}, done)
				}
			},
		},
		{
			name: "groups --watch",
			args: []string{"groups", "--watch"},
			setup: func(svc *fakeDaemon, done chan struct{}) {
				svc.subscribeGroups = func(s grpc.ServerStreamingServer[daemon.Groups]) error {
					frame := &daemon.Groups{Group: []*daemon.Group{{Tag: "proxy"}}}
					return streamTwoFrames(s, frame, frame, done)
				}
			},
		},
		{
			name: "outbounds --watch",
			args: []string{"outbounds", "--watch"},
			setup: func(svc *fakeDaemon, done chan struct{}) {
				svc.subscribeOutbounds = func(s grpc.ServerStreamingServer[daemon.OutboundList]) error {
					frame := &daemon.OutboundList{Outbounds: []*daemon.GroupItem{{Tag: "direct"}}}
					return streamTwoFrames(s, frame, frame, done)
				}
			},
		},
		{
			name: "connections --watch",
			args: []string{"connections", "--watch", "--interval", "10ms"},
			setup: func(svc *fakeDaemon, done chan struct{}) {
				svc.subscribeConnections = func(s grpc.ServerStreamingServer[daemon.ConnectionEvents]) error {
					return streamTwoFrames(s, &daemon.ConnectionEvents{Reset_: true}, &daemon.ConnectionEvents{}, done)
				}
			},
		},
		{
			name: "logs --follow",
			args: []string{"logs", "--follow"},
			setup: func(svc *fakeDaemon, done chan struct{}) {
				svc.subscribeLog = func(s grpc.ServerStreamingServer[daemon.Log]) error {
					first := &daemon.Log{Messages: []*daemon.Log_Message{{Level: daemon.LogLevel(sbx.LevelInfo), Message: "first"}}}
					second := &daemon.Log{Messages: []*daemon.Log_Message{{Level: daemon.LogLevel(sbx.LevelInfo), Message: "second"}}}
					return streamTwoFrames(s, first, second, done)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc := &fakeDaemon{}
			secondFrame := make(chan struct{})
			test.setup(svc, secondFrame)
			url := startFakeServer(t, svc)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				args := append([]string{"--url", url, "--timeout", "40ms"}, test.args...)
				_, err := executeCLI(ctx, args...)
				done <- err
			}()

			select {
			case <-secondFrame:
				cancel()
			case err := <-done:
				t.Fatalf("command exited before second frame past --timeout: %v", err)
			case <-time.After(2 * time.Second):
				cancel()
				t.Fatal("timed out waiting for second streaming frame")
			}
			if err := <-done; err != nil {
				t.Fatalf("streaming command returned error on cancel: %v", err)
			}
		})
	}
}
