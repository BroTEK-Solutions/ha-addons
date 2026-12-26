// Serve the minimum Supervisor API for an App with no MQTT broker.
package main

import (
	"io"
	"log"
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/addons/self/info", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"result":"ok","data":{"slug":"fixture_hwmon_drivers"}}`)
	})
	// In particular, /services/mqtt returns 404, as it does without a broker.
	log.Fatal(http.ListenAndServe("127.0.0.1:18080", mux))
}
