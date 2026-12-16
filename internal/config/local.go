package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Local is the validated content of config.json in the data folder: settings
// of this machine rather than of a repository.
type Local struct {
	// DockerHost, when set, is the only Docker engine Redpact uses.
	DockerHost string
	// Secrets are values by name, such as the agent token.
	// Nil when config.json has none.
	Secrets map[string]string
	// RuntimePort is runtime.port; zero when config.json does not set it.
	RuntimePort int
	// Report is this person's choice of how work reports are written;
	// a repository's settings win over it.
	Report Report
	// Delivery is this person's choice of the way of delivering offered
	// first; a repository's settings win over it.
	Delivery Delivery
	// Share is where verdict cards go; nil keeps them on this machine.
	Share *Share
}

type fileLocal struct {
	Schema   string            `json:"$schema"`
	Docker   fileDocker        `json:"docker"`
	Secrets  map[string]string `json:"secrets"`
	Runtime  fileRuntime       `json:"runtime"`
	Report   *fileReport       `json:"report"`
	Delivery *fileDelivery     `json:"delivery"`
	Share    *fileShare        `json:"share"`
}

type fileRuntime struct {
	Port *int `json:"port"`
}

type fileDocker struct {
	Host string `json:"host"`
}

// DefaultPort is where the runtime and its web UI listen unless config.json
// sets runtime.port. It is unassigned by IANA with no assigned port within
// 20 of it, unused by common development servers and databases, and below
// Kubernetes NodePorts (30000) and the ephemeral ranges of Linux (32768) and
// macOS (49152), so outgoing connections never take it.
const DefaultPort = 23357

// ListenPort returns the port the runtime listens on and whether the user
// chose it. Only the default may give way to a free port when it is taken.
func (l Local) ListenPort() (port int, fixed bool) {
	if l.RuntimePort != 0 {
		return l.RuntimePort, true
	}
	return DefaultPort, false
}

// ParseLocal decodes and validates config.json. Unknown keys are rejected, as
// in settings.json.
func ParseLocal(data []byte) (Local, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var raw fileLocal
	if err := dec.Decode(&raw); err != nil {
		return Local{}, err
	}
	host := raw.Docker.Host
	if host != "" && !strings.HasPrefix(host, "unix://") && !strings.HasPrefix(host, "tcp://") {
		return Local{}, errors.New("docker.host must start with unix:// or tcp://")
	}
	for name, value := range raw.Secrets {
		if !envName(name) {
			return Local{}, fmt.Errorf("secrets: name %q must match [A-Z_][A-Z0-9_]*", name)
		}
		if value == "" {
			return Local{}, fmt.Errorf("secrets: %s is empty", name)
		}
	}
	local := Local{DockerHost: host}
	if p := raw.Runtime.Port; p != nil {
		if *p < 1 || *p > 65535 {
			return Local{}, errors.New("runtime.port must be between 1 and 65535")
		}
		local.RuntimePort = *p
	}
	if len(raw.Secrets) > 0 {
		local.Secrets = raw.Secrets
	}
	report, err := parseReport(raw.Report)
	if err != nil {
		return Local{}, err
	}
	local.Report = report
	delivery, err := parseDelivery(raw.Delivery)
	if err != nil {
		return Local{}, err
	}
	local.Delivery = delivery
	share, err := parseShare(raw.Share, raw.Secrets)
	if err != nil {
		return Local{}, err
	}
	local.Share = share
	return local, nil
}

// envName reports whether name is an environment-style name, so a secret
// can be passed as a variable of the same name.
func envName(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		switch {
		case c == '_', c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
