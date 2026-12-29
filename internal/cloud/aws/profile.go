package aws

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Files are the shared files of AWS's tools, ~/.aws/config and
// ~/.aws/credentials, by section.
type files struct {
	profiles map[string]map[string]string
	keys     map[string]map[string]string // profiles as the credentials file has them
	sessions map[string]map[string]string // [sso-session NAME]
}

// Profile is the profile in use: AWS_PROFILE, else "default".
func Profile() string {
	if p := envvar.Get("AWS_PROFILE"); p != "" {
		return p
	}
	return "default"
}

func configFile() string { return sharedFile("AWS_CONFIG_FILE", "config") }

func credentialsFile() string { return sharedFile("AWS_SHARED_CREDENTIALS_FILE", "credentials") }

func sharedFile(variable, name string) string {
	if p := envvar.Get(variable); p != "" {
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			return awsHome(rest)
		}
		return p
	}
	return awsHome(filepath.Join(".aws", name))
}

// awsHome is a path below the home folder, "" without one: a relative path
// would be the project's.
func awsHome(rel string) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return ""
	}
	return filepath.Join(home, rel)
}

const maxShared = 1 << 20

func readShared() files {
	f := files{profiles: map[string]map[string]string{}, keys: map[string]map[string]string{}, sessions: map[string]map[string]string{}}
	for section, kv := range readINI(configFile()) {
		kind, name, two := strings.Cut(section, " ")
		name = strings.Trim(strings.TrimSpace(name), `"'`)
		switch {
		case section == "default":
			f.profiles["default"] = kv
		case two && kind == "profile":
			f.profiles[name] = kv
		case two && kind == "sso-session":
			f.sessions[name] = kv
		}
	}
	f.keys = readINI(credentialsFile())
	for name, kv := range f.keys {
		if f.profiles[name] == nil {
			f.profiles[name] = map[string]string{}
		}
		for k, v := range kv { // the credentials file goes first
			f.profiles[name][k] = v
		}
	}
	return f
}

func readINI(path string) map[string]map[string]string {
	out := map[string]map[string]string{}
	if path == "" {
		return out
	}
	data, err := disk.ReadRegular(path, maxShared)
	if err != nil {
		return out
	}
	var section map[string]string
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || line[0] == '#' || line[0] == ';' || line[0] == ' ' || line[0] == '\t' { // an indented line belongs to a nested setting
			continue
		}
		if line[0] == '[' {
			name, _, ok := strings.Cut(line[1:], "]")
			if section = nil; ok {
				name = strings.Join(strings.Fields(name), " ")
				if section = out[name]; section == nil {
					section = map[string]string{}
					out[name] = section
				}
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || section == nil {
			continue
		}
		for _, sign := range []string{" #", " ;", "\t#", "\t;"} {
			v, _, _ = strings.Cut(v, sign)
		}
		section[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return out
}

var regionName = lazyregexp.New(`^[a-z0-9]+(-[a-z0-9]+)+$`)

// ValidRegion reports whether s is shaped like a region's name. It becomes a
// part of the address that credentials are sent to.
func ValidRegion(s string) bool { return len(s) < 64 && regionName.MatchString(s) }

// DefaultRegion is what Claude Code uses when nothing names a region.
const DefaultRegion = "us-east-1"

// Region is the region in use and what names it, in Claude Code's order:
// AWS_REGION, AWS_DEFAULT_REGION, the profile's, us-east-1.
func Region() (region, source string) {
	for _, name := range []string{"AWS_REGION", "AWS_DEFAULT_REGION"} {
		if v := envvar.Get(name); ValidRegion(v) {
			return v, name
		}
	}
	name := Profile()
	if v := readShared().profiles[name]["region"]; ValidRegion(v) {
		return v, "profile " + name
	}
	return DefaultRegion, "the default"
}

// Domain is what the addresses of a region's services end in.
func Domain(region string) string {
	switch {
	case strings.HasPrefix(region, "cn-"):
		return "amazonaws.com.cn"
	case strings.HasPrefix(region, "eusc-"):
		return "amazonaws.eu"
	}
	return "amazonaws.com"
}

// Found reports, without asking any service, whether this computer has AWS
// credentials: in the environment or in AWS's files. A machine at AWS has them
// from its metadata service too, which is only asked when Bedrock is used.
func Found() bool {
	if envvar.Set("AWS_ACCESS_KEY_ID") && envvar.Set("AWS_SECRET_ACCESS_KEY") ||
		envvar.Set("AWS_WEB_IDENTITY_TOKEN_FILE") && envvar.Set("AWS_ROLE_ARN") ||
		envvar.Set("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI") || envvar.Set("AWS_CONTAINER_CREDENTIALS_FULL_URI") {
		return true
	}
	p := readShared().profiles[Profile()]
	for _, k := range []string{"aws_access_key_id", "role_arn", "sso_session", "sso_start_url", "credential_process", "login_session"} {
		if p[k] != "" {
			return true
		}
	}
	return false
}
