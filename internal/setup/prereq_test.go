package setup

import (
	"reflect"
	"testing"
)

func TestPrograms(t *testing.T) {
	tests := []struct {
		command string
		want    []string
	}{
		{"go test ./...", []string{"go"}},
		{"CGO_ENABLED=0 go test ./...", []string{"go"}},
		{"env -i FOO=1 npm test", []string{"npm"}},
		{"cd web && npm test", []string{"npm"}},
		{"./gradlew test", nil},
		{"make test; cargo test || true", []string{"make", "cargo"}},
		{"go vet ./... && go test ./...", []string{"go"}},
		{"exec uv run pytest", []string{"uv"}},
		{"go test ./... | tee out.log", []string{"go", "tee"}},
		{"", nil},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			if got := Programs(tt.command); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Programs(%q) = %q, want %q", tt.command, got, tt.want)
			}
		})
	}
}

func TestUses(t *testing.T) {
	got := Uses(map[string]string{
		"unit": "go test ./...",
		"vet":  "go vet ./...",
		"web":  "cd web && npm test",
		"wrap": "./gradlew test",
	})
	want := []Use{
		{Program: "go", UsedBy: []string{"unit", "vet"}},
		{Program: "npm", UsedBy: []string{"web"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Uses = %+v, want %+v", got, want)
	}
}

func TestInstall(t *testing.T) {
	mac := Platform{OS: "darwin", Managers: []string{"brew"}}
	bareMac := Platform{OS: "darwin"}
	ubuntu := Platform{OS: "linux", Managers: []string{"apt-get"}}
	fedora := Platform{OS: "linux", Managers: []string{"dnf"}}
	bareLinux := Platform{OS: "linux"}
	tests := []struct {
		name     string
		program  string
		platform Platform
		want     string
	}{
		{"git with brew", "git", mac, "brew install git"},
		{"git without brew", "git", bareMac, "xcode-select --install"},
		{"git on ubuntu", "git", ubuntu, "sudo apt-get install -y git"},
		{"go on ubuntu uses the distro name", "go", ubuntu, "sudo apt-get install -y golang-go"},
		{"go on fedora", "go", fedora, "sudo dnf install -y golang"},
		{"go without a manager", "go", bareLinux, "See https://go.dev/dl/"},
		{"brew tool without brew", "gradle", bareMac, "Install Homebrew (https://brew.sh), then run: brew install gradle"},
		{"own installer", "cargo", mac, "See https://rustup.rs"},
		{"corepack", "pnpm", ubuntu, "corepack enable pnpm"},
		{"unknown tool", "zig-test", mac, "Install zig-test and make sure it is on PATH."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Install(tt.program, tt.platform); got != tt.want {
				t.Fatalf("Install(%q) = %q, want %q", tt.program, got, tt.want)
			}
		})
	}
}

func TestDiagnose(t *testing.T) {
	mac := Platform{OS: "darwin", Managers: []string{"brew"}}
	goodGit := Probe{Path: "/usr/bin/git", Output: "git version 2.43.1 (Apple Git-150)"}
	docker := DockerFact{Addr: "unix:///var/run/docker.sock"}
	agents := map[string]Probe{"claude": {Path: "/bin/claude"}}

	t.Run("everything present", func(t *testing.T) {
		got := Diagnose(Facts{
			Platform: mac,
			Git:      goodGit,
			Tools:    []ToolFact{{Use: Use{Program: "go", UsedBy: []string{"unit"}}, Probe: Probe{Path: "/bin/go"}}},
			Docker:   docker,
			Agents:   agents,
		})
		want := Report{OK: true, Checks: []Check{
			{Name: "git", Kind: KindGit, Level: LevelOK, Version: "2.43.1", Path: "/usr/bin/git"},
			{Name: "go", Kind: KindTool, Level: LevelOK, Path: "/bin/go", UsedBy: []string{"unit"}},
			{Name: "docker", Kind: KindDocker, Level: LevelOK, Detail: "unix:///var/run/docker.sock"},
			{Name: "agent", Kind: KindAgent, Level: LevelOK, Detail: "claude"},
		}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Diagnose =\n%+v\nwant\n%+v", got, want)
		}
	})

	gitCases := []struct {
		name  string
		git   Probe
		level Level
		check Check
	}{
		{
			name:  "missing",
			git:   Probe{},
			level: LevelError,
			check: Check{Name: "git", Kind: KindGit, Level: LevelError, Detail: "not found on PATH", Install: "brew install git"},
		},
		{
			name:  "placeholder that cannot run",
			git:   Probe{Path: "/usr/bin/git", Err: "xcrun: error: invalid active developer path"},
			level: LevelError,
			check: Check{Name: "git", Kind: KindGit, Level: LevelError, Path: "/usr/bin/git", Detail: "cannot run: xcrun: error: invalid active developer path", Install: "brew install git"},
		},
		{
			name:  "too old",
			git:   Probe{Path: "/usr/bin/git", Output: "git version 2.25.1"},
			level: LevelError,
			check: Check{Name: "git", Kind: KindGit, Level: LevelError, Path: "/usr/bin/git", Version: "2.25.1", Detail: "2.43.1 or later is needed", Install: "brew install git"},
		},
		{
			name:  "just below the floor",
			git:   Probe{Path: "/usr/bin/git", Output: "git version 2.43.0"},
			level: LevelError,
			check: Check{Name: "git", Kind: KindGit, Level: LevelError, Path: "/usr/bin/git", Version: "2.43.0", Detail: "2.43.1 or later is needed", Install: "brew install git"},
		},
		{
			name:  "unreadable version",
			git:   Probe{Path: "/usr/bin/git", Output: "something else"},
			level: LevelWarning,
			check: Check{Name: "git", Kind: KindGit, Level: LevelWarning, Path: "/usr/bin/git", Detail: `cannot read the version from "something else"`},
		},
	}
	for _, tt := range gitCases {
		t.Run("git "+tt.name, func(t *testing.T) {
			got := Diagnose(Facts{Platform: mac, Git: tt.git, Docker: docker, Agents: agents})
			if !reflect.DeepEqual(got.Checks[0], tt.check) {
				t.Fatalf("git check =\n%+v\nwant\n%+v", got.Checks[0], tt.check)
			}
			if got.OK != (tt.level != LevelError) {
				t.Fatalf("OK = %v with a git %s", got.OK, tt.level)
			}
		})
	}

	t.Run("missing tool fails the report", func(t *testing.T) {
		got := Diagnose(Facts{
			Platform: mac,
			Git:      goodGit,
			Tools:    []ToolFact{{Use: Use{Program: "cargo", UsedBy: []string{"rust"}}}},
			Docker:   docker,
			Agents:   agents,
		})
		want := Check{Name: "cargo", Kind: KindTool, Level: LevelError, Detail: "not found on PATH", UsedBy: []string{"rust"}, Install: "See https://rustup.rs"}
		if got.OK || !reflect.DeepEqual(got.Checks[1], want) {
			t.Fatalf("Diagnose = %+v, want not OK with %+v", got, want)
		}
	})

	t.Run("docker and agents only warn", func(t *testing.T) {
		got := Diagnose(Facts{Platform: Platform{OS: "linux"}, Git: goodGit, Docker: DockerFact{Err: "no Docker host answered"}})
		if !got.OK {
			t.Fatalf("OK = false, want true: %+v", got)
		}
		wantDocker := Check{Name: "docker", Kind: KindDocker, Level: LevelWarning, Detail: "no Docker host answered", Install: dockerLinux}
		wantAgent := Check{Name: "agent", Kind: KindAgent, Level: LevelWarning, Detail: "neither claude nor codex is on PATH", Install: agentInstall}
		if !reflect.DeepEqual(got.Checks[1:], []Check{wantDocker, wantAgent}) {
			t.Fatalf("checks = %+v", got.Checks[1:])
		}
	})

	t.Run("unread settings are reported", func(t *testing.T) {
		got := Diagnose(Facts{Platform: mac, Git: goodGit, Docker: docker, Agents: agents, SettingsProblem: ".redpact/settings.json not found"})
		if !got.OK || got.Unchecked != ".redpact/settings.json not found" {
			t.Fatalf("Diagnose = %+v", got)
		}
	})
}
