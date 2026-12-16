package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseLocal(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    Local
		wantErr string
	}{
		{name: "empty object", data: `{}`},
		{name: "schema only", data: `{"$schema": "./config.schema.json"}`},
		{name: "unix host", data: `{"docker": {"host": "unix:///run/docker.sock"}}`, want: Local{DockerHost: "unix:///run/docker.sock"}},
		{name: "tcp host", data: `{"docker": {"host": "tcp://build:2375"}}`, want: Local{DockerHost: "tcp://build:2375"}},
		{name: "empty docker", data: `{"docker": {}}`},
		{name: "unknown key", data: `{"ports": 1}`, wantErr: `unknown field "ports"`},
		{name: "unknown docker key", data: `{"docker": {"context": "x"}}`, wantErr: `unknown field "context"`},
		{name: "bare path", data: `{"docker": {"host": "/var/run/docker.sock"}}`, wantErr: "docker.host must start with unix:// or tcp://"},
		{name: "ssh", data: `{"docker": {"host": "ssh://me@build"}}`, wantErr: "docker.host must start with unix:// or tcp://"},
		{name: "not JSON", data: `{`, wantErr: "unexpected EOF"},
		{
			name: "secrets",
			data: `{"secrets": {"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-x", "LLM_API_KEY": "k"}}`,
			want: Local{Secrets: map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-x", "LLM_API_KEY": "k"}},
		},
		{name: "empty secrets", data: `{"secrets": {}}`},
		{name: "runtime port", data: `{"runtime": {"port": 7400}}`, want: Local{RuntimePort: 7400}},
		{name: "empty runtime", data: `{"runtime": {}}`},
		{name: "port zero", data: `{"runtime": {"port": 0}}`, wantErr: "runtime.port must be between 1 and 65535"},
		{name: "port too high", data: `{"runtime": {"port": 70000}}`, wantErr: "runtime.port must be between 1 and 65535"},
		{name: "unknown runtime key", data: `{"runtime": {"host": "0.0.0.0"}}`, wantErr: `unknown field "host"`},
		{name: "lowercase secret name", data: `{"secrets": {"token": "x"}}`, wantErr: `secrets: name "token" must match [A-Z_][A-Z0-9_]*`},
		{name: "secret name with a digit first", data: `{"secrets": {"1TOKEN": "x"}}`, wantErr: `secrets: name "1TOKEN" must match`},
		{name: "empty secret value", data: `{"secrets": {"TOKEN": ""}}`, wantErr: `secrets: TOKEN is empty`},
		{name: "secret that is not a string", data: `{"secrets": {"TOKEN": 1}}`, wantErr: "cannot unmarshal number"},
		{name: "share", data: `{"share": {"url": "https://1.webtrigger.atlassian.app/public/t"}}`, want: Local{Share: &Share{URL: "https://1.webtrigger.atlassian.app/public/t"}}},
		{
			name: "signed share",
			data: `{"secrets": {"SHARE_KEY": "k"}, "share": {"url": "https://x.example/in", "key": "SHARE_KEY"}}`,
			want: Local{Secrets: map[string]string{"SHARE_KEY": "k"}, Share: &Share{URL: "https://x.example/in", Key: "SHARE_KEY"}},
		},
		{name: "share to this machine", data: `{"share": {"url": "http://127.0.0.1:9000/cards"}}`, want: Local{Share: &Share{URL: "http://127.0.0.1:9000/cards"}}},
		{name: "plain http share", data: `{"share": {"url": "http://x.example/in"}}`, wantErr: "share.url must be an https:// address"},
		{name: "share without url", data: `{"share": {}}`, wantErr: "share.url must be an https:// address"},
		{name: "share key not in secrets", data: `{"share": {"url": "https://x.example", "key": "NOPE"}}`, wantErr: "share.key names NOPE, which is not in secrets"},
		{name: "unknown share key", data: `{"share": {"url": "https://x.example", "token": "x"}}`, wantErr: `unknown field "token"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLocal([]byte(tt.data))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseLocal error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseLocal: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseLocal = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestListenPort(t *testing.T) {
	tests := []struct {
		name      string
		local     Local
		wantPort  int
		wantFixed bool
	}{
		{name: "default", local: Local{}, wantPort: DefaultPort, wantFixed: false},
		{name: "configured", local: Local{RuntimePort: 7400}, wantPort: 7400, wantFixed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port, fixed := tt.local.ListenPort()
			if port != tt.wantPort || fixed != tt.wantFixed {
				t.Fatalf("ListenPort = %d, %v; want %d, %v", port, fixed, tt.wantPort, tt.wantFixed)
			}
		})
	}
}
