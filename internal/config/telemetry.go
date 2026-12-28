package config

import (
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// onlyOwnTelemetry is said for a telemetry variable in a file of a project.
const onlyOwnTelemetry = "only your own settings and the managed ones say whether usage is sent, what of it and where"

// Telemetry is what the variables ask for. The administrator's go before the
// environment here, so that a person's cannot send usage, or the
// administrator's key, to another collector. The settings' "env" must have been
// applied (Load).
func Telemetry() telemetry.Config {
	managed := map[string]string{}
	for k, v := range ManagedOnly().Env {
		if envvar.Telemetry(k) {
			managed[strings.ToUpper(k)] = v
		}
	}
	return telemetry.Read(managed, os.Getenv)
}
