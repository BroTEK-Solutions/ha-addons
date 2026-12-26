package main

import (
	"bufio"
	"os"
	"path/filepath"
)

func init() {
	registerApp("hwmon_drivers", appRegistration{
		model: "Hardware Sensor Drivers",
		specs: func() []entitySpec {
			path := filepath.Join(envOr("HWMON_DRIVERS_STATE", "/run/hwmon-drivers"), "status")
			return []entitySpec{{
				Key:            "problem",
				Name:           "Driver problem",
				Component:      componentBinarySensor,
				DeviceClass:    "problem",
				EntityCategory: "diagnostic",
				Probe: probe{Kind: probeLocalStatus, LocalStatus: func() (bool, bool) {
					return hwmonDriverProblem(path)
				}},
			}}
		},
	})
}

func hwmonDriverProblem(path string) (problem, observed bool) {
	file, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer file.Close()
	// Read only the loader's state prefix; never publish the kernel or driver details.
	prefix, err := bufio.NewReader(file).ReadSlice(':')
	if err != nil {
		return false, false
	}
	switch string(prefix) {
	case "unsupported:", "degraded:":
		return true, true
	case "ready:":
		return false, true
	default:
		return false, false
	}
}
