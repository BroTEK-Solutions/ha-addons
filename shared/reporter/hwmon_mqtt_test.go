package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/packets"
)

func TestHwmonDriversPublishesProblemAndRecoveryOverMQTT(t *testing.T) {
	const kernelConfig = "CONFIG_TEST=y\n"
	const build = "fixture kernel build"
	const stateTopic = "brotek/repository_hwmon_drivers/state"
	const discoveryTopic = "homeassistant/binary_sensor/brotek_repository_hwmon_drivers/problem/config"
	tmp := t.TempDir()
	configPath := filepath.Join(tmp, "config.gz")
	file, err := os.Create(configPath)
	if err != nil {
		t.Fatal(err)
	}
	zip := gzip.NewWriter(file)
	if _, err := zip.Write([]byte(kernelConfig)); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	sets := filepath.Join(tmp, "sets")
	set := filepath.Join(sets, fmt.Sprintf("%x", sha256.Sum256([]byte(kernelConfig+build+"\n"))))
	if err := os.MkdirAll(set, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"load-order": "fixture\n", "fixture.ko": ""} {
		if err := os.WriteFile(filepath.Join(set, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HWMON_DRIVERS_STATE", filepath.Join(tmp, "state"))
	t.Setenv("HWMON_DRIVERS_SETS", sets)
	t.Setenv("HWMON_DRIVERS_CONFIG", configPath)
	t.Setenv("HWMON_DRIVERS_PROC_MODULES", filepath.Join(tmp, "modules"))
	t.Setenv("HWMON_DRIVERS_HWMON", filepath.Join(tmp, "hwmon"))
	t.Setenv("HWMON_DRIVERS_MODPROBE", "/bin/false")
	t.Setenv("REPORTER_INTERVAL_SECONDS", "5")

	load := func(t *testing.T, version, insmod string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "sh", "../../hwmon_drivers/rootfs/usr/bin/hwmon-drivers")
		cmd.Env = append(os.Environ(), "HWMON_DRIVERS_BUILD="+version, "HWMON_DRIVERS_INSMOD="+insmod)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("loader must not fail startup: %v\n%s", err, output)
		}
	}

	for _, tc := range []struct {
		name, version string
		recover       bool
	}{
		{"unsupported", "another kernel build", false},
		{"failed driver and recovery", build, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			load(t, tc.version, "/bin/false")
			port, events := mqttPeer(t)
			done, _ := startTestReporter(t, "hwmon_drivers", "", port)
			select {
			case err := <-done:
				done <- err // Leave the result for fixture cleanup too.
				t.Fatalf("reporter stopped before MQTT discovery: %v", err)
			case p := <-events:
				if _, ok := p.(*packets.Connect); !ok {
					t.Fatalf("expected MQTT CONNECT, got %T", p)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("reporter did not connect to MQTT")
			}
			p, ok := nextMQTT(t, events).(*packets.Publish)
			if !ok || !p.Retain || p.Topic != discoveryTopic {
				t.Fatalf("expected retained problem sensor discovery, got %+v", p)
			}
			var discovery discoveryPayload
			if err := json.Unmarshal(p.Payload, &discovery); err != nil {
				t.Fatal(err)
			}
			if discovery.DeviceClass != "problem" || discovery.StateTopic != stateTopic {
				t.Fatalf("problem sensor discovery: %+v", discovery)
			}

			awaitState := func(want string) {
				t.Helper()
				timer := time.NewTimer(7 * time.Second)
				defer timer.Stop()
				var state map[string]string
				for {
					select {
					case packet, open := <-events:
						if !open {
							t.Fatal("MQTT connection closed before publishing the problem state")
						}
						p, ok := packet.(*packets.Publish)
						if !ok || p.Topic != stateTopic || !p.Retain {
							continue
						}
						state = nil
						if err := json.Unmarshal(p.Payload, &state); err != nil {
							t.Fatal(err)
						}
						if state["problem"] == want {
							return
						}
					case <-timer.C:
						t.Fatalf("problem state = %q, want %q", state["problem"], want)
					}
				}
			}
			awaitState("ON")
			if tc.recover {
				load(t, tc.version, "/bin/true")
				awaitState("OFF")
			}
		})
	}
}
