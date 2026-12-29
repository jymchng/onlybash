//go:build !windows

package server

import (
	"os"
	"path/filepath"
	"strings"
)

// zoneFile names the computer's time zone on Linux and macOS.
var zoneFile = "/etc/localtime"

// zoneNow is the file of the zone. TZ may name it as well, which spares
// programs a look at each time; a place in TZ, such as Asia/Tokyo, stays.
func zoneNow() []byte {
	name := zoneFile
	if tz, set := os.LookupEnv("TZ"); set {
		if name = strings.TrimPrefix(tz, ":"); !filepath.IsAbs(name) {
			return nil
		}
	}
	b, _ := os.ReadFile(name)
	return b
}
