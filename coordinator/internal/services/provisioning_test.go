package services

import (
	"coordinator/internal/domain"
	"encoding/base64"
	"strings"
	"testing"
)

func TestNormalizePrivateKeyAddsTrailingNewline(t *testing.T) {
	key := "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----"
	got := normalizePrivateKey("  " + key + "  ")
	if got != key+"\n" {
		t.Fatalf("normalizePrivateKey() = %q, want key with trailing newline", got)
	}
	if normalizePrivateKey(" \n\t ") != "" {
		t.Fatal("normalizePrivateKey() should keep blank input blank")
	}
	if !strings.HasSuffix(normalizePrivateKey(key+"\n"), "PRIVATE KEY-----\n") {
		t.Fatal("normalizePrivateKey() should not add a second newline")
	}
}

func TestRuntimeCachePathSanitizesPlatform(t *testing.T) {
	service := &ProvisioningService{keysDir: "/keys"}
	got := service.runtimeCachePath("ubuntu-24.04-Linux/x86_64")
	want := "/keys/runtime-cache/ubuntu-24.04-Linux_x86_64-python.tar"
	if got != want {
		t.Fatalf("runtimeCachePath() = %q, want %q", got, want)
	}
	if got := service.runtimeCachePath(""); got != "/keys/runtime-cache/default-python.tar" {
		t.Fatalf("runtimeCachePath(empty) = %q", got)
	}
}

func TestFFmpegArchMatches(t *testing.T) {
	cases := []struct {
		goarch string
		uname  string
		want   bool
	}{
		{"amd64", "x86_64", true},
		{"amd64", "aarch64", false},
		{"arm64", "aarch64", true},
		{"arm64", "x86_64", false},
		{"386", "i686", true},
		{"arm", "armv7l", true},
		{"riscv64", "riscv64", false},
	}
	for _, tc := range cases {
		if got := ffmpegArchMatches(tc.goarch, tc.uname); got != tc.want {
			t.Errorf("ffmpegArchMatches(%q, %q) = %v, want %v", tc.goarch, tc.uname, got, tc.want)
		}
	}
}

func decodeRootlessBootstrap(t *testing.T, playbook string) string {
	t.Helper()
	start := strings.Index(playbook, "echo '")
	if start < 0 {
		t.Fatal("rootless playbook has no bootstrap command")
	}
	rest := playbook[start+len("echo '"):]
	end := strings.Index(rest, "' | base64 -d")
	if end < 0 {
		t.Fatal("rootless playbook bootstrap is not base64 encoded")
	}
	decoded, err := base64.StdEncoding.DecodeString(rest[:end])
	if err != nil {
		t.Fatalf("failed to decode rootless bootstrap: %v", err)
	}
	return string(decoded)
}

func TestRootlessPlaybookUsesBundledFFmpeg(t *testing.T) {
	service := &ProvisioningService{coordinatorURL: "https://coordinator.test", keysDir: "/keys"}
	worker := domain.Worker{ID: 7, Config: domain.WorkerConfig{
		Name:        "worker",
		SSHUser:     "devuser",
		StoragePath: "/home/devuser/data/videos",
		Threads:     2,
	}}
	seed := make([]byte, 32)

	bundled := service.rootlessPlaybook(worker, "/tmp/agent.py", "", seed, "ssh-ed25519 AAAA", false, "/home/devuser", "/opt/kfarm-tools/ffmpeg")
	bootstrap := decodeRootlessBootstrap(t, bundled)
	if !strings.Contains(bootstrap, "--no-install-recommends python3 python3.12 ca-certificates\n") {
		t.Fatal("bundled ffmpeg should keep the rootless apt runtime free of ffmpeg")
	}
	if strings.Contains(bootstrap, "--no-install-recommends python3 python3.12 ca-certificates ffmpeg") {
		t.Fatal("bundled ffmpeg should not be installed with apt")
	}
	if !strings.Contains(bootstrap, `export PATH="$HOME/.local/kfarm/bin:$R/usr/bin:$PATH"`) {
		t.Fatal("rootless Python wrapper should expose the bundled ffmpeg on PATH")
	}
	if !strings.Contains(bundled, `src: "/opt/kfarm-tools/ffmpeg"`) {
		t.Fatal("rootless playbook should copy the bundled ffmpeg binary")
	}

	fallback := service.rootlessPlaybook(worker, "/tmp/agent.py", "", seed, "ssh-ed25519 AAAA", false, "/home/devuser", "")
	fallbackBootstrap := decodeRootlessBootstrap(t, fallback)
	if !strings.Contains(fallbackBootstrap, "--no-install-recommends python3 python3.12 ca-certificates ffmpeg\n") {
		t.Fatal("without a bundled ffmpeg the rootless runtime should still install the distro package")
	}
	if strings.Contains(fallback, `src: "/opt/kfarm-tools/ffmpeg"`) {
		t.Fatal("without a bundled ffmpeg the rootless playbook must not copy a missing binary")
	}
}

func TestPlaybookUsesBundledFFmpegOnPath(t *testing.T) {
	service := &ProvisioningService{coordinatorURL: "https://coordinator.test", keysDir: "/keys"}
	worker := domain.Worker{ID: 8, Config: domain.WorkerConfig{
		Name:        "worker",
		SSHUser:     "devuser",
		StoragePath: "/data/videos",
		Threads:     2,
	}}
	seed := make([]byte, 32)

	bundled := service.playbook(worker, "/tmp/agent.py", "", seed, "ssh-ed25519 AAAA", "/opt/kfarm-tools/ffmpeg")
	if !strings.Contains(bundled, `src: "/opt/kfarm-tools/ffmpeg"`) {
		t.Fatal("system playbook should copy the bundled ffmpeg binary")
	}
	if !strings.Contains(bundled, "PATH=/opt/kfarm/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin") {
		t.Fatal("system playbook should put the bundled ffmpeg directory on PATH")
	}
	if strings.Contains(bundled, "Install optional media tools") {
		t.Fatal("system playbook should not install the distro ffmpeg when a bundled binary is available")
	}
	if !strings.Contains(bundled, "Ensure CA certificates for HTTPS media downloads") {
		t.Fatal("system playbook should ensure CA certificates are present for the static ffmpeg")
	}

	fallback := service.playbook(worker, "/tmp/agent.py", "", seed, "ssh-ed25519 AAAA", "")
	if !strings.Contains(fallback, "Install optional media tools") {
		t.Fatal("system playbook should keep the distro ffmpeg fallback")
	}
}

func TestPlaybookFallbackAgentRunsAsSSHUser(t *testing.T) {
	service := &ProvisioningService{coordinatorURL: "https://coordinator.test", keysDir: "/keys"}
	worker := domain.Worker{ID: 9, Config: domain.WorkerConfig{
		Name:        "worker",
		SSHUser:     "agent",
		StoragePath: "/data/videos",
		Threads:     2,
	}}
	seed := make([]byte, 32)

	rendered := service.playbook(worker, "/tmp/agent.py", "", seed, "ssh-ed25519 AAAA", "/opt/kfarm-tools/ffmpeg")
	if !strings.Contains(rendered, "owner: \"agent\"") || !strings.Contains(rendered, "path: /opt/kfarm/agent.log") {
		t.Fatal("system playbook should create the agent log owned by the SSH user")
	}
	if !strings.Contains(rendered, "    - name: Start the agent without systemd\n      become_user: \"agent\"\n") {
		t.Fatal("fallback nohup agent should run as the SSH user, not root")
	}

	rootWorker := domain.Worker{ID: 10, Config: domain.WorkerConfig{
		Name:        "root-worker",
		SSHUser:     "root",
		StoragePath: "/data/videos",
		Threads:     2,
	}}
	rootRendered := service.playbook(rootWorker, "/tmp/agent.py", "", seed, "ssh-ed25519 AAAA", "")
	if strings.Contains(rootRendered, "become_user:") {
		t.Fatal("root installs should not switch users when starting the fallback agent")
	}
}

func TestRootlessStoragePathRelocatesOutsideHome(t *testing.T) {
	cases := []struct {
		home       string
		configured string
		want       string
	}{
		{home: "/home/devuser", configured: "/data/videos", want: "/home/devuser/data/videos"},
		{home: "/home/devuser/", configured: "/data/videos", want: "/home/devuser/data/videos"},
		{home: "/home/devuser", configured: "/home/devuser/kfarm/videos", want: "/home/devuser/kfarm/videos"},
		{home: "/home/devuser", configured: "data/videos", want: "/home/devuser/data/videos"},
		{home: "/home/devuser", configured: "/", want: "/home/devuser/data/videos"},
	}
	for _, tc := range cases {
		if got := rootlessStoragePath(tc.home, tc.configured); got != tc.want {
			t.Errorf("rootlessStoragePath(%q, %q) = %q, want %q", tc.home, tc.configured, got, tc.want)
		}
	}
}
