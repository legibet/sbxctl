package sbx

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/legibet/sbxctl/internal/daemon"
)

type sessionTestService struct {
	daemon.UnimplementedStartedServiceServer
	getVersion func(context.Context) (*daemon.Version, error)
	heartbeat  func(grpc.ServerStreamingServer[daemon.ServiceStatus]) error
	status     func(grpc.ServerStreamingServer[daemon.Status]) error
	groups     func(grpc.ServerStreamingServer[daemon.Groups]) error
	outbounds  func(grpc.ServerStreamingServer[daemon.OutboundList]) error
}

func (s *sessionTestService) GetVersion(ctx context.Context, _ *emptypb.Empty) (*daemon.Version, error) {
	if s.getVersion != nil {
		return s.getVersion(ctx)
	}
	return &daemon.Version{Version: "1.14.0", ApiVersion: 4}, nil
}

func (*sessionTestService) GetStartedAt(context.Context, *emptypb.Empty) (*daemon.StartedAt, error) {
	return &daemon.StartedAt{StartedAt: 1_700_000_000}, nil
}

func (*sessionTestService) GetDefaultLogLevel(context.Context, *emptypb.Empty) (*daemon.DefaultLogLevel, error) {
	return &daemon.DefaultLogLevel{Level: daemon.LogLevel_INFO}, nil
}

func (s *sessionTestService) SubscribeServiceStatus(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.ServiceStatus]) error {
	if s.heartbeat != nil {
		return s.heartbeat(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (s *sessionTestService) SubscribeStatus(_ *daemon.SubscribeStatusRequest, stream grpc.ServerStreamingServer[daemon.Status]) error {
	if s.status != nil {
		return s.status(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (s *sessionTestService) SubscribeGroups(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.Groups]) error {
	if s.groups != nil {
		return s.groups(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (*sessionTestService) GetClashModeStatus(context.Context, *emptypb.Empty) (*daemon.ClashModeStatus, error) {
	return &daemon.ClashModeStatus{CurrentMode: "rule", ModeList: []string{"rule", "global"}}, nil
}

func (*sessionTestService) SubscribeClashMode(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.ClashMode]) error {
	<-stream.Context().Done()
	return stream.Context().Err()
}

func (s *sessionTestService) SubscribeOutbounds(_ *emptypb.Empty, stream grpc.ServerStreamingServer[daemon.OutboundList]) error {
	if s.outbounds != nil {
		return s.outbounds(stream)
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func TestSessionConnectedEventCarriesVersion(t *testing.T) {
	session := newSession(newTestClient(t, &sessionTestService{}, ""))
	defer session.Close()
	session.Start()
	event := nextConnEvent(t, session.Events())
	if event.State != StateConnected {
		t.Fatalf("state = %v, want connected", event.State)
	}
	if event.Info.Version != (Version{Version: "1.14.0", APIVersion: 4}) {
		t.Fatalf("version = %#v", event.Info.Version)
	}
}

func TestSessionUnsupportedStreamStopsAfterOneEvent(t *testing.T) {
	var calls atomic.Int32
	service := &sessionTestService{
		outbounds: func(grpc.ServerStreamingServer[daemon.OutboundList]) error {
			calls.Add(1)
			return status.Error(codes.Unimplemented, "outbounds unavailable")
		},
	}
	session := newSession(newTestClient(t, service, ""))
	defer session.Close()
	session.SetStream(StreamOutbounds, true)
	session.Start()

	deadline := time.After(2 * time.Second)
	for {
		select {
		case raw := <-session.Events():
			if event, ok := raw.(*UnavailableEvent); ok && event.Stream == StreamOutbounds {
				time.Sleep(20 * time.Millisecond)
				if got := calls.Load(); got != 1 {
					t.Fatalf("subscriptions = %d, want 1", got)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for unavailable event")
		}
	}
}

func TestSessionHeartbeatReconnectOrder(t *testing.T) {
	var calls atomic.Int32
	service := &sessionTestService{
		heartbeat: func(stream grpc.ServerStreamingServer[daemon.ServiceStatus]) error {
			if err := stream.Send(&daemon.ServiceStatus{Status: daemon.ServiceStatus_STARTED}); err != nil {
				return err
			}
			if calls.Add(1) == 1 {
				return status.Error(codes.Unavailable, "lost connection")
			}
			<-stream.Context().Done()
			return stream.Context().Err()
		},
	}
	session := newSession(newTestClient(t, service, ""))
	session.backoffStart = time.Millisecond
	session.backoffMax = time.Millisecond
	defer session.Close()
	session.Start()

	want := []ConnState{StateConnected, StateReconnecting, StateConnected}
	var got []ConnState
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for len(got) < len(want) {
		select {
		case event, ok := <-session.Events():
			if !ok {
				t.Fatal("events closed early")
			}
			switch e := event.(type) {
			case *ConnEvent:
				got = append(got, e.State)
			case *ClashModeEvent:
			default:
				t.Fatalf("unexpected heartbeat event: %T", event)
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for connection events, got %v", got)
		}
	}
	for i, state := range want {
		if got[i] != state {
			t.Fatalf("event %d state = %v, want %v", i, got[i], state)
		}
	}
}

func TestSessionCloseClosesEvents(t *testing.T) {
	session := newSession(newTestClient(t, &sessionTestService{}, ""))
	session.Start()
	_ = nextConnEvent(t, session.Events())
	closeAndDrain(t, session)
}

func TestSessionPostConnectAuthFailure(t *testing.T) {
	var statusCalls, heartbeatCalls, outboundsCalls atomic.Int32
	heartbeatStarted := make(chan struct{})
	heartbeatCanceled := make(chan struct{})
	service := &sessionTestService{
		heartbeat: func(stream grpc.ServerStreamingServer[daemon.ServiceStatus]) error {
			if heartbeatCalls.Add(1) == 1 {
				close(heartbeatStarted)
			}
			<-stream.Context().Done()
			close(heartbeatCanceled)
			return stream.Context().Err()
		},
		status: func(stream grpc.ServerStreamingServer[daemon.Status]) error {
			statusCalls.Add(1)
			select {
			case <-heartbeatStarted:
			case <-stream.Context().Done():
				return stream.Context().Err()
			}
			return status.Error(codes.Unauthenticated, "secret rotated")
		},
		outbounds: func(grpc.ServerStreamingServer[daemon.OutboundList]) error {
			outboundsCalls.Add(1)
			return nil
		},
	}
	session := newSession(newTestClient(t, service, ""))
	session.backoffStart = time.Millisecond
	session.backoffMax = time.Millisecond
	session.Start()

	if got := nextConnEvent(t, session.Events()); got.State != StateConnected {
		t.Fatalf("first state = %v, want connected", got.State)
	}
	failed := nextConnEvent(t, session.Events())
	if failed.State != StateFailed || KindOf(failed.Err) != KindAuth {
		t.Fatalf("second event = %#v (kind %v), want failed/auth", failed, KindOf(failed.Err))
	}
	waitClosed(t, heartbeatCanceled, "heartbeat stream to be canceled")

	session.SetStream(StreamOutbounds, true)
	if extra := closeAndDrainConnEvents(t, session); len(extra) != 0 {
		t.Fatalf("unexpected conn events after StateFailed: %#v", extra)
	}
	if statusCalls.Load() != 1 || heartbeatCalls.Load() != 1 || outboundsCalls.Load() != 0 {
		t.Fatalf("subscriptions: status=%d heartbeat=%d outbounds=%d, want 1, 1, 0",
			statusCalls.Load(), heartbeatCalls.Load(), outboundsCalls.Load())
	}
}

func TestSessionPostConnectIncompatibleVersion(t *testing.T) {
	var versionCalls, heartbeatCalls atomic.Int32
	statusStarted := make(chan struct{})
	statusCanceled := make(chan struct{})
	service := &sessionTestService{
		getVersion: func(context.Context) (*daemon.Version, error) {
			if versionCalls.Add(1) == 1 {
				return &daemon.Version{Version: "1.14.0", ApiVersion: 4}, nil
			}
			return &daemon.Version{Version: "1.13.0", ApiVersion: 3}, nil
		},
		heartbeat: func(stream grpc.ServerStreamingServer[daemon.ServiceStatus]) error {
			if heartbeatCalls.Add(1) == 1 {
				select {
				case <-statusStarted:
				case <-stream.Context().Done():
					return stream.Context().Err()
				}
				return status.Error(codes.Unavailable, "restarting")
			}
			if err := stream.Send(&daemon.ServiceStatus{Status: daemon.ServiceStatus_STARTED}); err != nil {
				return err
			}
			<-stream.Context().Done()
			return stream.Context().Err()
		},
		status: func(stream grpc.ServerStreamingServer[daemon.Status]) error {
			close(statusStarted)
			<-stream.Context().Done()
			close(statusCanceled)
			return stream.Context().Err()
		},
	}
	session := newSession(newTestClient(t, service, ""))
	session.backoffStart = time.Millisecond
	session.backoffMax = time.Millisecond
	session.Start()

	if got := nextConnEvent(t, session.Events()); got.State != StateConnected {
		t.Fatalf("first state = %v, want connected", got.State)
	}
	if got := nextConnEvent(t, session.Events()); got.State != StateReconnecting {
		t.Fatalf("second state = %v, want reconnecting", got.State)
	}
	failed := nextConnEvent(t, session.Events())
	if failed.State != StateFailed || KindOf(failed.Err) != KindIncompatible {
		t.Fatalf("third event = %#v (kind %v), want failed/incompatible", failed, KindOf(failed.Err))
	}
	waitClosed(t, statusCanceled, "status stream to be canceled")
	if extra := closeAndDrainConnEvents(t, session); len(extra) != 0 {
		t.Fatalf("unexpected conn events after StateFailed: %#v", extra)
	}
}

func TestSessionConcurrentFatalErrorsEmitSingleFailedEvent(t *testing.T) {
	release := make(chan struct{})
	var ready atomic.Int32
	failOnRelease := func() error {
		if ready.Add(1) == 3 {
			close(release)
		}
		<-release
		return status.Error(codes.Unauthenticated, "secret rotated")
	}
	service := &sessionTestService{
		heartbeat: func(grpc.ServerStreamingServer[daemon.ServiceStatus]) error { return failOnRelease() },
		status:    func(grpc.ServerStreamingServer[daemon.Status]) error { return failOnRelease() },
		groups:    func(grpc.ServerStreamingServer[daemon.Groups]) error { return failOnRelease() },
	}
	session := newSession(newTestClient(t, service, ""))
	session.backoffStart = time.Millisecond
	session.backoffMax = time.Millisecond
	session.Start()

	if got := nextConnEvent(t, session.Events()); got.State != StateConnected {
		t.Fatalf("first state = %v, want connected", got.State)
	}
	failed := nextConnEvent(t, session.Events())
	if failed.State != StateFailed || KindOf(failed.Err) != KindAuth {
		t.Fatalf("second event = %#v (kind %v), want failed/auth", failed, KindOf(failed.Err))
	}
	if extra := closeAndDrainConnEvents(t, session); len(extra) != 0 {
		t.Fatalf("unexpected conn events after StateFailed: %#v", extra)
	}
}

func waitClosed(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func closeAndDrain(t *testing.T, session *Session) {
	t.Helper()
	_ = closeAndDrainConnEvents(t, session)
}

func closeAndDrainConnEvents(t *testing.T, session *Session) []*ConnEvent {
	t.Helper()
	done := make(chan []*ConnEvent, 1)
	go func() {
		session.Close()
		var events []*ConnEvent
		for raw := range session.Events() {
			if event, ok := raw.(*ConnEvent); ok {
				events = append(events, event)
			}
		}
		done <- events
	}()
	select {
	case events := <-done:
		return events
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return and close Events")
		return nil
	}
}

func nextConnEvent(t *testing.T, events <-chan Event) *ConnEvent {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("events closed")
			}
			if connected, ok := event.(*ConnEvent); ok {
				return connected
			}
		case <-timer.C:
			t.Fatal("timed out waiting for connection event")
		}
	}
}
