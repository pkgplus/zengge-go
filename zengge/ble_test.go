package zengge

import (
	"errors"
	"testing"
	"time"
)

func TestDisconnectCallbackCanReenterController(t *testing.T) {
	controller := &BLEController{
		session:    NewSession(),
		deviceInfo: &DeviceInfo{MAC: "AA:BB:CC:DD:EE:FF", MeshAddress: 1},
		statusCh:   make(chan *LightStatus, 1),
	}
	controller.session.SetKey(make([]byte, 16))
	controller.connected = true
	callbackDone := make(chan error, 1)
	controller.OnDisconnect = func(err error) {
		callbackDone <- controller.SendCommand(&Command{OpCode: OpCtrlStatusQuery})
	}

	disconnectDone := make(chan error, 1)
	go func() { disconnectDone <- controller.Disconnect() }()

	select {
	case err := <-disconnectDone:
		if err != nil {
			t.Fatalf("Disconnect failed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Disconnect deadlocked while invoking callback")
	}
	select {
	case err := <-callbackDone:
		if !errors.Is(err, ErrNotConnected) {
			t.Fatalf("reentrant command returned %v, want ErrNotConnected", err)
		}
	case <-time.After(time.Second):
		t.Fatal("OnDisconnect callback did not complete")
	}
}

func TestStaleDisconnectDoesNotStopFutureDisconnectHandling(t *testing.T) {
	controller := &BLEController{
		session:    NewSession(),
		deviceInfo: &DeviceInfo{MAC: "AA:BB:CC:DD:EE:FF", MeshAddress: 1},
		statusCh:   make(chan *LightStatus, 1),
	}
	controller.session.SetKey(make([]byte, 16))
	controller.connected = true
	checks := []bool{true, false}
	controller.connectedProbe = func() (bool, error) {
		value := checks[0]
		checks = checks[1:]
		return value, nil
	}
	callbackDone := make(chan struct{}, 1)
	controller.OnDisconnect = func(error) { callbackDone <- struct{}{} }

	if controller.handleRemoteDisconnect(errors.New("stale")) {
		t.Fatal("stale disconnect was treated as real")
	}
	if !controller.IsConnected() {
		t.Fatal("stale disconnect cleared the active session")
	}
	if !controller.handleRemoteDisconnect(errors.New("real")) {
		t.Fatal("real disconnect was ignored")
	}
	if controller.IsConnected() {
		t.Fatal("real disconnect left the session connected")
	}
	select {
	case <-callbackDone:
	case <-time.After(time.Second):
		t.Fatal("real disconnect did not dispatch OnDisconnect")
	}
}

func TestCallbacksPreserveCommitOrder(t *testing.T) {
	controller := &BLEController{}
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	order := make(chan string, 2)
	controller.queueCallback(func() {
		close(firstStarted)
		<-releaseFirst
		order <- "connect"
	})
	<-firstStarted
	controller.queueCallback(func() { order <- "disconnect" })
	close(releaseFirst)

	if got := <-order; got != "connect" {
		t.Fatalf("first callback = %q, want connect", got)
	}
	if got := <-order; got != "disconnect" {
		t.Fatalf("second callback = %q, want disconnect", got)
	}
}
