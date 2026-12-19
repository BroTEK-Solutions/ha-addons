package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/packets"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A wire-level MQTT peer acknowledges actual client publications. It lets the
// test observe retained payloads and the last will without a Docker daemon.
func mqttPeer(t *testing.T) (int, <-chan packets.Packet) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan packets.Packet, 64)
	done := make(chan struct{})
	t.Cleanup(func() {
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(12 * time.Second):
			t.Error("MQTT fixture did not stop")
		}
	})
	go func() {
		defer close(done)
		defer close(events)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		for {
			packet, err := packets.ReadPacket(conn)
			if err != nil {
				return
			}
			if _, ping := packet.Content.(*packets.Pingreq); !ping {
				events <- packet.Content
			}
			var reply packets.Packet
			switch p := packet.Content.(type) {
			case *packets.Connect:
				reply = &packets.Connack{Properties: &packets.Properties{}}
			case *packets.Publish:
				if p.QoS == 1 {
					reply = &packets.Puback{PacketID: p.PacketID, Properties: &packets.Properties{}}
				}
			case *packets.Pingreq:
				reply = &packets.Pingresp{}
			case *packets.Disconnect:
				return
			}
			if reply != nil {
				if _, err := reply.WriteTo(conn); err != nil {
					return
				}
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, events
}

func startTestReporter(t *testing.T, app, enabled string, port int, credentials ...func() (string, string)) (chan error, context.CancelFunc) {
	t.Helper()
	// Keep run()'s real collection path, but redirect only its fixed local probe
	// addresses to a fixture rather than touching services on the test host.
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("alloy_config_last_load_successful 1\n"))
	}))
	t.Cleanup(health.Close)
	baseTransport := http.DefaultTransport
	http.DefaultTransport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "127.0.0.1:12345", "127.0.0.1:4050", "127.0.0.1:8090", "127.0.0.1:9633":
			r = r.Clone(r.Context())
			r.URL.Host = health.Listener.Addr().String()
		}
		return baseTransport.RoundTrip(r)
	})
	t.Cleanup(func() { http.DefaultTransport = baseTransport })
	supervisor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/addons/self/info":
			_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"slug":"repository_%s","name":"Custom display name","version":"1.0.0"}}`, app)
		case "/services/mqtt":
			username, password := "", ""
			if len(credentials) != 0 {
				username, password = credentials[0]()
			}
			_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"host":"127.0.0.1","port":%d,"username":%q,"password":%q}}`, port, username, password)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(supervisor.Close)
	t.Setenv("SUPERVISOR_URL", supervisor.URL)
	t.Setenv("SUPERVISOR_TOKEN", "fixture-token")
	t.Setenv("REPORTER_APP", app)
	t.Setenv("REPORTER_MQTT_ENABLED", enabled)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("reporter stopped: %v", err)
			}
		case <-time.After(6 * time.Second):
			t.Error("reporter did not stop")
		}
	})
	return done, cancel
}

func nextMQTT(t *testing.T, events <-chan packets.Packet) packets.Packet {
	t.Helper()
	select {
	case p, ok := <-events:
		if !ok {
			t.Fatal("MQTT connection closed unexpectedly")
		}
		return p
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for MQTT packet")
		return nil
	}
}

func TestDisabledReporterWithdrawsRetainedTopicsAndIdles(t *testing.T) {
	port, events := mqttPeer(t)
	done, _ := startTestReporter(t, "alloy", "false", port)
	connect, ok := nextMQTT(t, events).(*packets.Connect)
	if !ok || connect.WillFlag {
		t.Fatal("cleanup connection must not leave a will that recreates retained availability")
	}
	want := map[string]bool{
		"homeassistant/binary_sensor/brotek_repository_alloy/ready/config":         false,
		"homeassistant/binary_sensor/brotek_repository_alloy/healthy/config":       false,
		"homeassistant/binary_sensor/brotek_repository_alloy/config_loaded/config": false,
		"homeassistant/sensor/brotek_repository_alloy/version/config":              false,
		"brotek/repository_alloy/state":                                            false,
		"brotek/repository_alloy/availability":                                     false,
	}
	for range len(want) {
		p, ok := nextMQTT(t, events).(*packets.Publish)
		if !ok {
			t.Fatal("expected retained deletion")
		}
		seen, exists := want[p.Topic]
		if !exists || seen || len(p.Payload) != 0 || !p.Retain || p.QoS != 1 {
			t.Fatalf("unexpected cleanup publication: topic=%s retain=%v qos=%d payload=%q", p.Topic, p.Retain, p.QoS, p.Payload)
		}
		want[p.Topic] = true
	}
	if _, ok := nextMQTT(t, events).(*packets.Disconnect); !ok {
		t.Fatal("cleanup must disconnect instead of polling health or publishing online")
	}
	assertNoPahoGoroutines(t)
	select {
	case err := <-done:
		done <- err
		t.Fatal("disabled reporter must idle to avoid an s6 restart loop")
	default:
	}
}

func TestEnabledReporterPublishesReadableProductAndStableIdentity(t *testing.T) {
	for app, model := range map[string]string{
		"alloy":              "Grafana Alloy",
		"grafana_pdc":        "Grafana Private Data Source Connect",
		"grafana_sm":         "Grafana Synthetic Monitoring Probe",
		"grafana_sm_browser": "Grafana Synthetic Monitoring Probe with Browser Checks",
		"smartctl_exporter":  "S.M.A.R.T. Disk Health Exporter",
	} {
		t.Run(app, func(t *testing.T) {
			port, events := mqttPeer(t)
			// An absent flag preserves pre-option installations.
			startTestReporter(t, app, "", port)
			connect, ok := nextMQTT(t, events).(*packets.Connect)
			if !ok || !connect.WillFlag {
				t.Fatal("enabled reporter must retain availability will")
			}
			p, ok := nextMQTT(t, events).(*packets.Publish)
			if !ok || !p.Retain {
				t.Fatal("expected retained discovery")
			}
			var payload discoveryPayload
			if err := json.Unmarshal(p.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Device.Model != model || payload.Device.Name != "Custom display name" {
				t.Errorf("product model or display name wrong: %+v", payload.Device)
			}
			if len(payload.Device.Identifiers) != 1 || payload.Device.Identifiers[0] != "brotek_repository_"+app {
				t.Errorf("device identity changed: %+v", payload.Device)
			}
			// Reach the running state before cancellation. Cancelling halfway
			// through discovery races Paho's connection teardown with Publish.
			for {
				p, ok := nextMQTT(t, events).(*packets.Publish)
				if !ok {
					t.Fatal("expected publication before first health state")
				}
				if p.Topic == "brotek/repository_"+app+"/state" {
					break
				}
			}
		})
	}
}

// Exercise two actual MQTT sessions, dropping the socket after the first state
// as a broker/network failure would. Credentials rotate before reconnection.
func TestReconnectRefreshesCredentialsAndRepublishesDiscovery(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan packets.Packet, 64)
	var rotated atomic.Bool
	done := make(chan struct{})
	t.Cleanup(func() { listener.Close(); <-done })
	go func() {
		defer close(done)
		defer close(events)
		for attempt := 0; attempt < 2; attempt++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			for {
				p, err := packets.ReadPacket(conn)
				if err != nil {
					break
				}
				if _, ping := p.Content.(*packets.Pingreq); !ping {
					events <- p.Content
				}
				var reply packets.Packet
				switch p := p.Content.(type) {
				case *packets.Pingreq:
					reply = &packets.Pingresp{}
				case *packets.Connect:
					reply = &packets.Connack{Properties: &packets.Properties{}}
				case *packets.Publish:
					if p.QoS == 1 {
						reply = &packets.Puback{PacketID: p.PacketID, Properties: &packets.Properties{}}
					}
				case *packets.Disconnect:
					conn.Close()
					return
				}
				if reply != nil {
					if _, err := reply.WriteTo(conn); err != nil {
						break
					}
				}
				if p, ok := p.Content.(*packets.Publish); ok && p.Topic == "brotek/repository_alloy/state" && attempt == 0 {
					rotated.Store(true)
					break
				}
			}
			conn.Close()
		}
	}()
	startTestReporter(t, "alloy", "true", listener.Addr().(*net.TCPAddr).Port, func() (string, string) {
		if rotated.Load() {
			return "new-user", "new-password"
		}
		return "old-user", "old-password"
	})
	for session := 0; session < 2; session++ {
		connect, ok := nextMQTT(t, events).(*packets.Connect)
		if !ok {
			t.Fatal("expected CONNECT")
		}
		expected := "old-user"
		if session == 1 {
			expected = "new-user"
		}
		expectedPassword := "old-password"
		if session == 1 {
			expectedPassword = "new-password"
		}
		if connect.Username != expected || string(connect.Password) != expectedPassword {
			t.Fatalf("session %d uses stale credentials", session)
		}
		discovery, online := 0, false
		for {
			packet := nextMQTT(t, events)
			p, ok := packet.(*packets.Publish)
			if !ok {
				t.Fatalf("expected publication, got %T: %+v", packet, packet)
			}
			if strings.HasSuffix(p.Topic, "/config") {
				discovery++
			}
			if p.Topic == "brotek/repository_alloy/availability" && string(p.Payload) == "online" {
				online = true
			}
			if p.Topic == "brotek/repository_alloy/state" {
				if discovery != 4 || !online {
					t.Fatalf("session %d missing discovery/online: %d %v", session, discovery, online)
				}
				break
			}
		}
	}
}

// Prove AC2 end-to-end over wire-level MQTT: when smartctl_exporter is idle
// (no disks picked) and nothing answers on :9633, the published state reports
// running=OFF, healthy=OFF (no problem fault) and omits version (unknown).
func TestSmartctlExporterIdlePublishesNoFaultOverMQTT(t *testing.T) {
	modePath := filepath.Join(t.TempDir(), "mode")
	if err := os.WriteFile(modePath, []byte("idle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REPORTER_SMARTCTL_MODE_FILE", modePath)

	port, events := mqttPeer(t)

	// Force local :9633 probes to fail as when the exporter is intentionally not running.
	baseTransport := http.DefaultTransport
	http.DefaultTransport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "127.0.0.1:9633" {
			return nil, errors.New("connection refused (exporter idle)")
		}
		return baseTransport.RoundTrip(r)
	})
	t.Cleanup(func() { http.DefaultTransport = baseTransport })

	supervisor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/addons/self/info":
			_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"slug":"repository_smartctl_exporter","name":"S.M.A.R.T. Disk Health Exporter","version":"0.1.0"}}`)
		case "/services/mqtt":
			_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"host":"127.0.0.1","port":%d,"username":"","password":""}}`, port)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(supervisor.Close)
	t.Setenv("SUPERVISOR_URL", supervisor.URL)
	t.Setenv("SUPERVISOR_TOKEN", "fixture-token")
	t.Setenv("REPORTER_APP", "smartctl_exporter")
	t.Setenv("REPORTER_MQTT_ENABLED", "true")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("reporter stopped: %v", err)
			}
		case <-time.After(6 * time.Second):
			t.Error("reporter did not stop")
		}
	})

	for {
		packet := nextMQTT(t, events)
		pub, ok := packet.(*packets.Publish)
		if !ok || pub.Topic != "brotek/repository_smartctl_exporter/state" {
			continue
		}
		var state map[string]any
		if err := json.Unmarshal(pub.Payload, &state); err != nil {
			t.Fatal(err)
		}
		if state["running"] != "OFF" {
			t.Errorf("idle running = %v, want OFF", state["running"])
		}
		if state["healthy"] != "OFF" {
			t.Errorf("idle healthy (problem) = %v, want OFF (no fault)", state["healthy"])
		}
		if _, present := state["version"]; present {
			t.Errorf("idle version should be omitted (unknown), got %v", state["version"])
		}
		return
	}
}

type shutdownProtocolEvent struct {
	kind string
	pub  *packets.Publish
	err  error
}

type reporterFixture struct {
	cancel context.CancelFunc
	done   <-chan struct{}
	err    func() error
}

func startReporterFixture(t *testing.T, app, enabled string, supervisorHandler, healthHandler http.HandlerFunc) reporterFixture {
	t.Helper()
	if healthHandler == nil {
		healthHandler = func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("alloy_config_last_load_successful 1\n"))
		}
	}
	health := httptest.NewServer(healthHandler)
	t.Cleanup(health.Close)
	baseTransport := http.DefaultTransport
	http.DefaultTransport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "127.0.0.1:12345", "127.0.0.1:4050", "127.0.0.1:8090":
			r = r.Clone(r.Context())
			r.URL.Host = health.Listener.Addr().String()
		}
		return baseTransport.RoundTrip(r)
	})
	t.Cleanup(func() { http.DefaultTransport = baseTransport })
	supervisor := httptest.NewServer(supervisorHandler)
	t.Cleanup(supervisor.Close)
	t.Setenv("SUPERVISOR_URL", supervisor.URL)
	t.Setenv("SUPERVISOR_TOKEN", "fixture-token")
	t.Setenv("REPORTER_APP", app)
	t.Setenv("REPORTER_MQTT_ENABLED", enabled)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	done := make(chan struct{})
	var runErr error
	go func() {
		runErr = run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
			if runErr != nil && !errors.Is(runErr, context.Canceled) {
				t.Errorf("reporter stopped: %v", runErr)
			}
		case <-time.After(6 * time.Second):
			t.Error("reporter did not stop")
		}
	})
	return reporterFixture{
		cancel: cancel,
		done:   done,
		err:    func() error { return runErr },
	}
}

func standardSupervisorHandler(app string, port int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/addons/self/info":
			_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"slug":"repository_%s","name":"Custom display name","version":"1.0.0"}}`, app)
		case "/services/mqtt":
			_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"host":"127.0.0.1","port":%d,"username":"","password":""}}`, port)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// orderlyShutdownPeer verifies wire-level QoS 1 acknowledgement ordering: when
// the client publishes offline availability, the peer waits pubackDelay before
// writing PUBACK and reports an error if DISCONNECT or socket close arrives first.
func orderlyShutdownPeer(t *testing.T, availabilityTopic string, pubackDelay time.Duration) (int, <-chan shutdownProtocolEvent, <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan shutdownProtocolEvent, 64)
	done := make(chan struct{})
	t.Cleanup(func() {
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("orderly shutdown MQTT peer did not stop")
		}
	})
	go func() {
		defer close(done)
		defer close(events)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		for {
			packet, err := packets.ReadPacket(conn)
			if err != nil {
				events <- shutdownProtocolEvent{kind: "eof", err: err}
				return
			}
			switch p := packet.Content.(type) {
			case *packets.Connect:
				if _, err := (&packets.Connack{Properties: &packets.Properties{}}).WriteTo(conn); err != nil {
					events <- shutdownProtocolEvent{kind: "error", err: err}
					return
				}
			case *packets.Publish:
				events <- shutdownProtocolEvent{kind: "publish", pub: p}
				if p.QoS == 1 {
					isOffline := p.Topic == availabilityTopic && string(p.Payload) == payloadOffline
					if isOffline {
						_ = conn.SetReadDeadline(time.Now().Add(pubackDelay))
						early, readErr := packets.ReadPacket(conn)
						_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
						if readErr == nil {
							events <- shutdownProtocolEvent{
								kind: "early-packet-before-puback",
								err:  fmt.Errorf("received %T before PUBACK was sent", early.Content),
							}
							return
						}
						var netErr net.Error
						if !errors.As(readErr, &netErr) || !netErr.Timeout() {
							events <- shutdownProtocolEvent{
								kind: "early-packet-before-puback",
								err:  fmt.Errorf("connection closed before PUBACK was sent: %w", readErr),
							}
							return
						}
					}
					if _, err := (&packets.Puback{PacketID: p.PacketID, Properties: &packets.Properties{}}).WriteTo(conn); err != nil {
						events <- shutdownProtocolEvent{kind: "error", err: err}
						return
					}
					if isOffline {
						events <- shutdownProtocolEvent{kind: "puback-sent", pub: p}
					}
				}
			case *packets.Pingreq:
				if _, err := (&packets.Pingresp{}).WriteTo(conn); err != nil {
					events <- shutdownProtocolEvent{kind: "error", err: err}
					return
				}
			case *packets.Disconnect:
				events <- shutdownProtocolEvent{kind: "disconnect"}
				return
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, events, done
}

func nextShutdownEvent(t *testing.T, events <-chan shutdownProtocolEvent) shutdownProtocolEvent {
	t.Helper()
	select {
	case ev, ok := <-events:
		if !ok {
			t.Fatal("MQTT peer channel closed unexpectedly")
		}
		return ev
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for MQTT shutdown protocol event")
		return shutdownProtocolEvent{}
	}
}

func assertOfflineAckedBeforeDisconnect(t *testing.T, events <-chan shutdownProtocolEvent, availabilityTopic string) {
	t.Helper()
	ev := nextShutdownEvent(t, events)
	if ev.kind != "publish" || ev.pub == nil {
		t.Fatalf("offline availability was not acknowledged before disconnect: expected retained offline PUBLISH, got %s (%v)", ev.kind, ev.err)
	}
	if ev.pub.Topic != availabilityTopic || string(ev.pub.Payload) != payloadOffline || !ev.pub.Retain || ev.pub.QoS != 1 {
		t.Fatalf("offline availability was not acknowledged before disconnect: unexpected publish topic=%s payload=%q retain=%v qos=%d",
			ev.pub.Topic, string(ev.pub.Payload), ev.pub.Retain, ev.pub.QoS)
	}
	ev = nextShutdownEvent(t, events)
	if ev.kind != "puback-sent" {
		t.Fatalf("offline availability was not acknowledged before disconnect: connection ended before PUBACK (%s: %v)", ev.kind, ev.err)
	}
	ev = nextShutdownEvent(t, events)
	if ev.kind != "disconnect" {
		t.Fatalf("expected MQTT DISCONNECT after offline PUBACK, got %s (%v)", ev.kind, ev.err)
	}
}

func pahoGoroutineStacks() []string {
	buf := make([]byte, 64*1024)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, len(buf)*2)
	}
	var leaked []string
	for _, block := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(block, "github.com/eclipse/paho.golang/autopaho") ||
			strings.Contains(block, "github.com/eclipse/paho.golang/paho.") ||
			strings.Contains(block, "github.com/eclipse/paho.golang/paho/") {
			leaked = append(leaked, block)
		}
	}
	return leaked
}

func assertNoPahoGoroutines(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(1 * time.Second)
	for {
		leaked := pahoGoroutineStacks()
		if len(leaked) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("leaked paho/autopaho goroutines:\n%s", strings.Join(leaked, "\n\n"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOrderlyShutdownPublishesAndAcknowledgesOfflineBeforeDisconnect(t *testing.T) {
	const availabilityTopic = "brotek/repository_alloy/availability"
	const stateTopic = "brotek/repository_alloy/state"

	t.Run("idle", func(t *testing.T) {
		port, events, peerDone := orderlyShutdownPeer(t, availabilityTopic, 100*time.Millisecond)
		fixture := startReporterFixture(t, "alloy", "true", standardSupervisorHandler("alloy", port), nil)

		onlineSeen := false
		for {
			ev := nextShutdownEvent(t, events)
			if ev.kind != "publish" {
				t.Fatalf("expected startup publication, got %s (%v)", ev.kind, ev.err)
			}
			if ev.pub.Topic == availabilityTopic && string(ev.pub.Payload) == payloadOnline {
				onlineSeen = true
			}
			if ev.pub.Topic == stateTopic {
				if !onlineSeen {
					t.Fatal("expected online availability before first state")
				}
				break
			}
		}

		stopStarted := time.Now()
		fixture.cancel()

		assertOfflineAckedBeforeDisconnect(t, events, availabilityTopic)

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("orderly shutdown exceeded bounded wait")
		}
		if err := fixture.err(); err != nil {
			t.Fatalf("orderly shutdown returned unexpected error: %v", err)
		}
		if elapsed := time.Since(stopStarted); elapsed >= 2*time.Second {
			t.Fatalf("orderly shutdown took %s, want well below shutdown timeout", elapsed)
		}
		select {
		case <-peerDone:
		case <-time.After(2 * time.Second):
			t.Fatal("MQTT peer did not observe session end")
		}
		assertNoPahoGoroutines(t)
	})

	t.Run("during_probe_collection", func(t *testing.T) {
		port, events, peerDone := orderlyShutdownPeer(t, availabilityTopic, 100*time.Millisecond)
		probeStarted := make(chan struct{})
		var once sync.Once
		release := make(chan struct{})

		fixture := startReporterFixture(
			t,
			"alloy",
			"true",
			standardSupervisorHandler("alloy", port),
			func(w http.ResponseWriter, r *http.Request) {
				once.Do(func() { close(probeStarted) })
				select {
				case <-r.Context().Done():
				case <-release:
				}
			},
		)
		t.Cleanup(func() { close(release) })

		for {
			ev := nextShutdownEvent(t, events)
			if ev.kind != "publish" {
				t.Fatalf("expected discovery/online publication, got %s (%v)", ev.kind, ev.err)
			}
			if ev.pub.Topic == availabilityTopic && string(ev.pub.Payload) == payloadOnline {
				break
			}
		}

		select {
		case <-probeStarted:
		case <-time.After(4 * time.Second):
			t.Fatal("health probe never started")
		}

		stopStarted := time.Now()
		fixture.cancel()

		assertOfflineAckedBeforeDisconnect(t, events, availabilityTopic)

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("orderly shutdown during probe collection exceeded bounded wait")
		}
		if err := fixture.err(); err != nil {
			t.Fatalf("orderly shutdown returned unexpected error: %v", err)
		}
		if elapsed := time.Since(stopStarted); elapsed >= 2*time.Second {
			t.Fatalf("orderly shutdown took %s, want well below shutdown timeout", elapsed)
		}
		select {
		case <-peerDone:
		case <-time.After(2 * time.Second):
			t.Fatal("MQTT peer did not observe session end")
		}
		assertNoPahoGoroutines(t)
	})
}

func TestCancellationDuringStartupRemainsBoundedWithoutGoroutineLeaks(t *testing.T) {
	t.Run("broker_lookup_blocked", func(t *testing.T) {
		entered := make(chan struct{})
		var once sync.Once
		release := make(chan struct{})

		fixture := startReporterFixture(t, "alloy", "true", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/addons/self/info":
				_, _ = w.Write([]byte(`{"result":"ok","data":{"slug":"repository_alloy","name":"Custom display name","version":"1.0.0"}}`))
			case "/services/mqtt":
				once.Do(func() { close(entered) })
				select {
				case <-r.Context().Done():
				case <-release:
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}, nil)
		t.Cleanup(func() { close(release) })

		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("broker lookup never started")
		}

		stopStarted := time.Now()
		fixture.cancel()

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("cancellation during blocked broker lookup was not bounded")
		}
		if !errors.Is(fixture.err(), context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", fixture.err())
		}
		if elapsed := time.Since(stopStarted); elapsed >= time.Second {
			t.Fatalf("cancellation during blocked broker lookup took %s", elapsed)
		}
		assertNoPahoGoroutines(t)
	})

	t.Run("broker_lookup_absent", func(t *testing.T) {
		entered := make(chan struct{})
		var once sync.Once

		fixture := startReporterFixture(t, "alloy", "true", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/addons/self/info":
				_, _ = w.Write([]byte(`{"result":"ok","data":{"slug":"repository_alloy","name":"Custom display name","version":"1.0.0"}}`))
			case "/services/mqtt":
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"result":"error","message":"no mqtt"}`))
				once.Do(func() { close(entered) })
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}, nil)

		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("broker lookup never occurred")
		}
		// Give awaitBroker a moment to enter its 60s retry sleep.
		time.Sleep(25 * time.Millisecond)

		stopStarted := time.Now()
		fixture.cancel()

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("cancellation while waiting for absent broker was not bounded")
		}
		if !errors.Is(fixture.err(), context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", fixture.err())
		}
		if elapsed := time.Since(stopStarted); elapsed >= time.Second {
			t.Fatalf("cancellation while waiting for absent broker took %s", elapsed)
		}
		assertNoPahoGoroutines(t)
	})

	t.Run("connect_packet_builder_blocked", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		var accepted atomic.Int32
		acceptDone := make(chan struct{})
		t.Cleanup(func() {
			_ = listener.Close()
			<-acceptDone
		})
		go func() {
			defer close(acceptDone)
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				accepted.Add(1)
				_ = conn.Close()
			}
		}()
		port := listener.Addr().(*net.TCPAddr).Port

		entered := make(chan struct{})
		var lookups atomic.Int32
		var once sync.Once
		release := make(chan struct{})

		fixture := startReporterFixture(t, "alloy", "true", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/addons/self/info":
				_, _ = w.Write([]byte(`{"result":"ok","data":{"slug":"repository_alloy","name":"Custom display name","version":"1.0.0"}}`))
			case "/services/mqtt":
				if lookups.Add(1) == 1 {
					_, _ = fmt.Fprintf(w, `{"result":"ok","data":{"host":"127.0.0.1","port":%d,"username":"","password":""}}`, port)
					return
				}
				once.Do(func() { close(entered) })
				select {
				case <-r.Context().Done():
				case <-release:
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}, nil)
		t.Cleanup(func() { close(release) })

		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("ConnectPacketBuilder lookup never started")
		}

		stopStarted := time.Now()
		fixture.cancel()

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("cancellation during ConnectPacketBuilder lookup was not bounded")
		}
		if !errors.Is(fixture.err(), context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", fixture.err())
		}
		if elapsed := time.Since(stopStarted); elapsed >= time.Second {
			t.Fatalf("cancellation during ConnectPacketBuilder lookup took %s", elapsed)
		}
		assertNoPahoGoroutines(t)
		if got := accepted.Load(); got != 0 {
			t.Fatalf("expected no broker dial after ConnectPacketBuilder cancellation, got %d", got)
		}
	})

	t.Run("connection_handshake_stalled", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		var accepted atomic.Int32
		connectSeen := make(chan struct{})
		peerClosed := make(chan struct{})
		var connectOnce sync.Once
		var closeOnce sync.Once
		peerDone := make(chan struct{})
		var connsMu sync.Mutex
		var conns []net.Conn
		t.Cleanup(func() {
			_ = listener.Close()
			connsMu.Lock()
			for _, c := range conns {
				_ = c.Close()
			}
			connsMu.Unlock()
			<-peerDone
		})
		go func() {
			var wg sync.WaitGroup
			defer close(peerDone)
			defer wg.Wait()
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				connsMu.Lock()
				conns = append(conns, conn)
				connsMu.Unlock()
				accepted.Add(1)
				wg.Add(1)
				go func(c net.Conn) {
					defer wg.Done()
					defer c.Close()
					_ = c.SetDeadline(time.Now().Add(10 * time.Second))
					if packet, err := packets.ReadPacket(c); err == nil {
						if _, ok := packet.Content.(*packets.Connect); ok {
							connectOnce.Do(func() { close(connectSeen) })
						}
					}
					// Hold open without sending CONNACK until client closes the socket.
					buf := make([]byte, 16)
					_, _ = c.Read(buf)
					closeOnce.Do(func() { close(peerClosed) })
				}(conn)
			}
		}()
		port := listener.Addr().(*net.TCPAddr).Port

		fixture := startReporterFixture(t, "alloy", "true", standardSupervisorHandler("alloy", port), nil)

		select {
		case <-connectSeen:
		case <-time.After(2 * time.Second):
			t.Fatal("broker never received CONNECT packet")
		}

		stopStarted := time.Now()
		fixture.cancel()

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("cancellation during stalled MQTT handshake was not bounded")
		}
		if !errors.Is(fixture.err(), context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", fixture.err())
		}
		if elapsed := time.Since(stopStarted); elapsed >= time.Second {
			t.Fatalf("cancellation during stalled MQTT handshake took %s", elapsed)
		}
		select {
		case <-peerClosed:
		case <-time.After(2 * time.Second):
			t.Fatal("stalled MQTT handshake socket was not closed on cancellation")
		}
		assertNoPahoGoroutines(t)
		time.Sleep(50 * time.Millisecond)
		if got := accepted.Load(); got != 1 {
			t.Fatalf("expected exactly 1 connection attempt without reconnect leak, got %d", got)
		}
	})

	t.Run("disabled_cleanup_stalled", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		cleanupStarted := make(chan struct{})
		peerClosed := make(chan struct{})
		peerDone := make(chan struct{})
		t.Cleanup(func() {
			_ = listener.Close()
			<-peerDone
		})
		go func() {
			defer close(peerDone)
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			defer close(peerClosed)
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			for {
				packet, err := packets.ReadPacket(conn)
				if err != nil {
					return
				}
				switch packet.Content.(type) {
				case *packets.Connect:
					if _, err := (&packets.Connack{Properties: &packets.Properties{}}).WriteTo(conn); err != nil {
						return
					}
				case *packets.Publish:
					// Signal first cleanup publish and withhold PUBACK to stall withdrawDiscovery.
					select {
					case <-cleanupStarted:
					default:
						close(cleanupStarted)
					}
				case *packets.Disconnect:
					return
				}
			}
		}()
		port := listener.Addr().(*net.TCPAddr).Port

		fixture := startReporterFixture(t, "alloy", "false", standardSupervisorHandler("alloy", port), nil)

		select {
		case <-cleanupStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("disabled cleanup publish never arrived")
		}

		stopStarted := time.Now()
		fixture.cancel()

		select {
		case <-fixture.done:
		case <-time.After(2 * time.Second):
			t.Fatal("cancellation during stalled disabled cleanup was not bounded")
		}
		if !errors.Is(fixture.err(), context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", fixture.err())
		}
		if elapsed := time.Since(stopStarted); elapsed >= time.Second {
			t.Fatalf("cancellation during stalled disabled cleanup took %s", elapsed)
		}
		select {
		case <-peerClosed:
		case <-time.After(2 * time.Second):
			t.Fatal("disabled cleanup peer connection did not close on cancellation")
		}
		assertNoPahoGoroutines(t)
	})
}
