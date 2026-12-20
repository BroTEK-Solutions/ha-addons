package main

import "fmt"

const (
	componentBinarySensor = "binary_sensor"
	componentSensor       = "sensor"
)

// entitySpec is one Home Assistant entity this reporter publishes.
type entitySpec struct {
	Key            string // object id suffix and the key inside the state payload
	Name           string
	Component      string
	DeviceClass    string
	EntityCategory string
	Icon           string
	Invert         bool // Positive upstream signal represented as a problem sensor.
	Probe          probe
}

type appRegistration struct {
	model string
	specs func() []entitySpec
}

var appRegistry = map[string]appRegistration{}

func registerApp(name string, reg appRegistration) {
	if name == "" {
		panic("reporter registration requires a non-empty App name")
	}
	if reg.specs == nil {
		panic(fmt.Sprintf("reporter registration for %q requires a specs factory", name))
	}
	if _, exists := appRegistry[name]; exists {
		panic(fmt.Sprintf("duplicate reporter registration for App %q", name))
	}
	appRegistry[name] = reg
}

// The entity sets are deliberately small and chosen to survive upstream version
// changes. Every entity is backed either by an HTTP endpoint whose contract is
// documented by the upstream project, or by a metric whose absence resolves to
// unknown rather than to a confident wrong answer. Guessing at a richer set of
// series would produce entities that silently start lying after an upstream
// rename, which is worse than not having them.
func specsFor(app string) ([]entitySpec, error) {
	reg, ok := appRegistry[app]
	if !ok {
		return nil, fmt.Errorf("no entity specification for App %q", app)
	}
	return reg.specs(), nil
}

func modelFor(app string) string {
	if reg, ok := appRegistry[app]; ok && reg.model != "" {
		return reg.model
	}
	return app
}
