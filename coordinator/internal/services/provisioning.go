package services

import (
	"bytes"
	"context"
	"coordinator/internal/domain"
	st "coordinator/internal/storage"
	"coordinator/internal/utility"
	"coordinator/pkg/sse"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Errors
var (
	ErrEmptyCoordinatorPublicKey = utility.NewInternalError("coordinator key mustn't be empty")
	ErrFailedToConnectViaSSH     = utility.NewConflictError("failed to connect via ssh using provided data")
	ErrFailedToGenerateSSHKeys   = utility.NewInternalError("failed to generate keys")
	ErrFailedToSaveKey           = utility.NewInternalError("failed to save generated keys")
	ErrMissingSSHCredentials     = utility.NewValidationError("either ssh_password or ssh_key must be provided")
	ErrAnsibleNotAvailable       = utility.NewInternalError("ansible-playbook is not installed in the coordinator image")
	ErrAgentSourceUnavailable    = utility.NewInternalError("worker agent source is not available")
	ErrProvisioningFailed        = utility.NewConflictError("failed to provision the remote agent")
	ErrAgentRestartFailed        = utility.NewConflictError("failed to restart the worker agent")
)

// ProvisioningService deploys the worker agent over Ansible
type ProvisioningService struct {
	coordinatorURL string
	agentProxy     string
	agentNoProxy   string
	keysDir        string
	agentSource    string
	ffmpegSource   string
	rootlessMu     sync.Mutex
}

// resolveAgentSource finds the canonical agent file kept outside the coordinator
func resolveAgentSource() string {
	if path := strings.TrimSpace(os.Getenv("KFARM_AGENT_SOURCE")); path != "" {
		return path
	}
	for _, path := range []string{"/opt/kfarm-agent/main.py", "agent/main.py", "../agent/main.py"} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// resolveFFmpegSource finds the static ffmpeg binary bundled in the coordinator
// image. Workers receive it directly instead of downloading the full distro
// ffmpeg package and its codec dependencies on every provisioning run.
func resolveFFmpegSource() string {
	for _, candidate := range []string{strings.TrimSpace(os.Getenv("KFARM_FFMPEG_SOURCE")), "/opt/kfarm-tools/ffmpeg"} {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Size() > 0 {
			return candidate
		}
	}
	return ""
}

// NewProvisioningService creates a new ProvisioningService
func NewProvisioningService(_ context.Context, _ *sse.Hub, _ st.Storage, pubKey string) (*ProvisioningService, error) {
	if pubKey == "" {
		return nil, ErrEmptyCoordinatorPublicKey
	}

	// Workers on other machines cannot reach "localhost", so allow a dedicated
	// agent-facing URL that is independent from the browser-facing address.
	coordinatorURL := strings.TrimSpace(os.Getenv("KFARM_AGENT_COORDINATOR_URL"))
	if coordinatorURL == "" {
		coordinatorURL = strings.TrimSpace(os.Getenv("COORDINATOR_PUBLIC_URL"))
	}
	if coordinatorURL == "" {
		domainName := strings.TrimSpace(os.Getenv("DOMAIN"))
		if domainName == "" {
			domainName = "localhost"
		}
		coordinatorURL = "https://" + domainName + ":9000"
	}

	return &ProvisioningService{
		coordinatorURL: strings.TrimRight(coordinatorURL, "/"),
		agentProxy:     strings.TrimSpace(os.Getenv("KFARM_AGENT_HTTP_PROXY")),
		agentNoProxy:   agentNoProxy(coordinatorURL),
		keysDir:        "/keys",
		agentSource:    resolveAgentSource(),
		ffmpegSource:   resolveFFmpegSource(),
	}, nil
}

// agentNoProxy builds a no_proxy list that keeps coordinator and storage
// traffic off the worker proxy. Operators can override it explicitly.
func agentNoProxy(coordinatorURL string) string {
	if value := strings.TrimSpace(os.Getenv("KFARM_AGENT_NO_PROXY")); value != "" {
		return value
	}
	hosts := []string{"localhost", "127.0.0.1", "gateway", "backend", "db", "s3"}
	if parsed, err := url.Parse(coordinatorURL); err == nil && parsed.Hostname() != "" {
		hosts = append(hosts, parsed.Hostname())
	}
	return strings.Join(hosts, ",")
}

// Setup provisions the worker over Ansible and returns the managed SSH key path
// and the storage path actually used on the worker. The managed key is
// authorized on the host so the web terminal works later.
func (s *ProvisioningService) Setup(ctx context.Context, worker domain.Worker, signingSeed []byte, sshPassword, userPrivateKey string) (string, string, error) {
	if sshPassword == "" && userPrivateKey == "" {
		return "", "", ErrMissingSSHCredentials
	}
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		slog.Error("ansible-playbook is missing", "error", err)
		return "", "", ErrAnsibleNotAvailable
	}
	if len(signingSeed) != ed25519.SeedSize {
		return "", "", ErrFailedToGenerateSSHKeys
	}

	target, err := detectProvisioningTarget(worker, sshPassword, userPrivateKey)
	if err != nil {
		slog.Warn("Failed to inspect provisioning target", "workerID", worker.ID, "host", worker.Config.Host, "error", err)
		return "", "", err
	}
	runtimeCache := ""
	if target.Rootless {
		// Rootless bootstrap downloads a private Python runtime on first use.
		// Serialize rootless installs so the first worker populates the local
		// cache and the rest receive it over the LAN instead of racing apt.
		s.rootlessMu.Lock()
		defer s.rootlessMu.Unlock()
		slog.Info("Provisioning without root privileges", "workerID", worker.ID, "user", worker.Config.SSHUser, "home", target.Home, "storage", target.StoragePath)
		runtimeCache = s.runtimeCachePath(target.Platform)
	}
	ffmpegSource := compatibleFFmpegSource(s.ffmpegSource, target.Arch)
	if ffmpegSource != "" {
		slog.Info("Using bundled static ffmpeg", "workerID", worker.ID, "source", ffmpegSource, "arch", target.Arch)
	} else if s.ffmpegSource != "" {
		slog.Warn("Bundled ffmpeg does not match the worker architecture, falling back to the distro package", "workerID", worker.ID, "workerArch", target.Arch, "coordinatorArch", runtime.GOARCH)
	}

	managedKeyPath, managedKeyLine, err := s.createManagedKey(worker)
	if err != nil {
		return "", "", err
	}
	cleanupKey := true
	defer func() {
		if cleanupKey {
			_ = os.Remove(managedKeyPath)
		}
	}()

	workDir, err := os.MkdirTemp("", fmt.Sprintf("kfarm-provision-%d-", worker.ID))
	if err != nil {
		slog.Error("Failed to create provisioning directory", "error", err)
		return "", "", utility.NewInternalError("failed to create a provisioning directory")
	}
	defer os.RemoveAll(workDir)

	if s.agentSource == "" {
		slog.Error("Worker agent source is missing")
		return "", "", ErrAgentSourceUnavailable
	}
	agentPath, err := filepath.Abs(s.agentSource)
	if err != nil {
		slog.Error("Failed to resolve the agent path", "error", err)
		return "", "", ErrAgentSourceUnavailable
	}
	if info, err := os.Stat(agentPath); err != nil || info.IsDir() {
		slog.Error("Worker agent source is not readable", "path", agentPath, "error", err)
		return "", "", ErrAgentSourceUnavailable
	}
	caCertPath := s.caCertPath()
	if target.Rootless {
		worker.Config.StoragePath = target.StoragePath
	}

	keyPath := ""
	if userPrivateKey != "" {
		keyPath = filepath.Join(workDir, "provision_key")
		if err := os.WriteFile(keyPath, []byte(normalizePrivateKey(userPrivateKey)), 0600); err != nil {
			slog.Error("Failed to write the provided private key", "error", err)
			return "", "", ErrFailedToSaveKey
		}
	}

	inventoryPath := filepath.Join(workDir, "inventory.yml")
	if err := os.WriteFile(inventoryPath, []byte(s.inventory(worker, sshPassword, keyPath, target.Rootless, target.Home)), 0600); err != nil {
		slog.Error("Failed to write the Ansible inventory", "error", err)
		return "", "", utility.NewInternalError("failed to write the ansible inventory")
	}

	playbookPath := filepath.Join(workDir, "playbook.yml")
	renderedPlaybook := s.playbook(worker, agentPath, caCertPath, signingSeed, managedKeyLine, ffmpegSource)
	if target.Rootless {
		renderedPlaybook = s.rootlessPlaybook(worker, agentPath, caCertPath, signingSeed, managedKeyLine, caCertPath != "", target.Home, ffmpegSource)
	}
	if err := os.WriteFile(playbookPath, []byte(renderedPlaybook), 0600); err != nil {
		slog.Error("Failed to write the Ansible playbook", "error", err)
		return "", "", utility.NewInternalError("failed to write the ansible playbook")
	}

	if runtimeCache != "" {
		if info, err := os.Stat(runtimeCache); err == nil && info.Size() > 0 {
			if err := uploadRuntimeCache(worker, sshPassword, userPrivateKey, target.Home, runtimeCache); err != nil {
				slog.Warn("Failed to upload cached rootless runtime", "workerID", worker.ID, "platform", target.Platform, "error", err)
			} else {
				slog.Info("Uploaded cached rootless runtime", "workerID", worker.ID, "platform", target.Platform, "bytes", info.Size())
			}
		}
	}

	provisionCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(provisionCtx, "ansible-playbook", "-i", inventoryPath, playbookPath)
	cmd.Env = append(os.Environ(),
		"ANSIBLE_HOST_KEY_CHECKING=False",
		"ANSIBLE_NOCOLOR=1",
		"ANSIBLE_RETRY_FILES_ENABLED=False",
		"ANSIBLE_STDOUT_CALLBACK=default",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		tail := strings.TrimSpace(string(output))
		if len(tail) > 2000 {
			tail = tail[len(tail)-2000:]
		}
		slog.Error("Ansible provisioning failed",
			"workerID", worker.ID, "host", worker.Config.Host, "error", err, "output", tail)
		return "", "", fmt.Errorf("%w: %s", ErrProvisioningFailed, tail)
	}

	if runtimeCache != "" {
		if info, err := os.Stat(runtimeCache); errors.Is(err, os.ErrNotExist) || (err == nil && info.Size() == 0) {
			if err := downloadRuntimeCache(worker, sshPassword, userPrivateKey, target.Home, runtimeCache); err != nil {
				slog.Warn("Failed to cache the rootless runtime", "workerID", worker.ID, "platform", target.Platform, "error", err)
			} else {
				slog.Info("Cached the rootless runtime", "workerID", worker.ID, "platform", target.Platform)
			}
		}
	}

	cleanupKey = false
	slog.Info("Ansible provisioning finished", "workerID", worker.ID, "host", worker.Config.Host)
	return managedKeyPath, worker.Config.StoragePath, nil
}

// Restart restarts the installed agent on a worker over its managed SSH key.
// A worker whose agent was never installed returns a clear error instead of
// being marked online optimistically.
func (s *ProvisioningService) Restart(ctx context.Context, worker domain.Worker) error {
	keyBytes, err := os.ReadFile(worker.Config.SSHKey)
	if err != nil {
		return fmt.Errorf("%w: managed ssh key is unavailable: %v", ErrAgentRestartFailed, err)
	}
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err != nil {
		return fmt.Errorf("%w: invalid managed ssh key: %v", ErrAgentRestartFailed, err)
	}
	config := &ssh.ClientConfig{
		User:            worker.Config.SSHUser,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}
	address := net.JoinHostPort(worker.Config.Host, strconv.Itoa(int(worker.Config.SSHPort)))
	client, err := ssh.Dial("tcp", address, config)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAgentRestartFailed, err)
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAgentRestartFailed, err)
	}
	defer session.Close()

	script := `set -u
ROOTLESS="$HOME/.local/kfarm"
if [ -f "$ROOTLESS/agent.py" ]; then
  pkill -f "$ROOTLESS/agent[.]py" 2>/dev/null || true
  sleep 1
  pkill -9 -f "$ROOTLESS/agent[.]py" 2>/dev/null || true
  cd "$ROOTLESS"
  set -a
  . "$ROOTLESS/agent.env"
  set +a
  nohup "$ROOTLESS/bin/python3" "$ROOTLESS/agent.py" >> "$ROOTLESS/agent.log" 2>&1 < /dev/null &
  exit 0
fi
if [ -f /opt/kfarm/agent.py ]; then
  if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    if [ "$(id -u)" = "0" ]; then
      systemctl restart kfarm-agent
      exit $?
    fi
    if command -v sudo >/dev/null 2>&1 && sudo -n systemctl restart kfarm-agent; then
      exit 0
    fi
    echo "KFARM agent uses systemd and requires root or passwordless sudo" >&2
    exit 1
  fi
  pkill -f '/opt/kfarm/agent[.]py' 2>/dev/null || sudo -n pkill -f '/opt/kfarm/agent[.]py' 2>/dev/null || true
  sleep 1
  pkill -9 -f '/opt/kfarm/agent[.]py' 2>/dev/null || sudo -n pkill -9 -f '/opt/kfarm/agent[.]py' 2>/dev/null || true
  cd /opt/kfarm
  set -a
  . /opt/kfarm/agent.env
  set +a
  LOG=/opt/kfarm/agent.log
  if [ -e "$LOG" ] && [ ! -w "$LOG" ]; then
    LOG=/opt/kfarm/agent-restart.log
  fi
  nohup /usr/bin/python3 /opt/kfarm/agent.py >> "$LOG" 2>&1 < /dev/null &
  exit 0
fi
echo "KFARM agent is not installed on the worker" >&2
exit 1
`
	type result struct {
		output []byte
		err    error
	}
	// Feed the script over stdin instead of passing it as the remote command.
	// pkill -f matches full command lines, so a script embedded in `sh -c`
	// would match its own start command (`.../agent.py`) and terminate the
	// SSH session with SIGTERM before the agent can be restarted.
	session.Stdin = strings.NewReader(script)
	done := make(chan result, 1)
	go func() {
		output, err := session.CombinedOutput("sh -s")
		done <- result{output: output, err: err}
	}()
	select {
	case <-ctx.Done():
		_ = client.Close()
		return ctx.Err()
	case res := <-done:
		if res.err != nil {
			tail := strings.TrimSpace(string(res.output))
			if len(tail) > 1000 {
				tail = tail[len(tail)-1000:]
			}
			slog.Error("Worker agent restart failed", "workerID", worker.ID, "host", worker.Config.Host, "error", res.err, "output", tail)
			if tail == "" {
				tail = res.err.Error()
			}
			return fmt.Errorf("%w: %s", ErrAgentRestartFailed, tail)
		}
	}
	slog.Info("Worker agent restart requested", "workerID", worker.ID, "host", worker.Config.Host)
	return nil
}

// createManagedKey generates and stores the key the coordinator uses for terminal access
func (s *ProvisioningService) createManagedKey(worker domain.Worker) (string, string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", ErrFailedToGenerateSSHKeys
	}

	block, err := ssh.MarshalPrivateKey(priv, fmt.Sprintf("kfarm-worker-%d", worker.ID))
	if err != nil {
		return "", "", ErrFailedToGenerateSSHKeys
	}

	if err := os.MkdirAll(s.keysDir, 0700); err != nil {
		slog.Error("Failed to create the keys directory", "path", s.keysDir, "error", err)
		return "", "", ErrFailedToSaveKey
	}

	safeName := regexp.MustCompile(`[^a-zA-Z0-9_-]+`).ReplaceAllString(worker.Config.Name, "_")
	safeName = strings.Trim(safeName, "_")
	if safeName == "" {
		safeName = "worker"
	}

	keyPath := filepath.Join(s.keysDir, fmt.Sprintf("%s_%d.pem", safeName, worker.ID))
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		slog.Error("Failed to save the managed SSH key", "path", keyPath, "error", err)
		return "", "", ErrFailedToSaveKey
	}

	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", ErrFailedToGenerateSSHKeys
	}
	keyLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	return keyPath, keyLine, nil
}

type provisioningTarget struct {
	Rootless    bool
	Home        string
	StoragePath string
	Platform    string
	Arch        string
}

func ffmpegArchMatches(goarch, uname string) bool {
	uname = strings.ToLower(strings.TrimSpace(uname))
	switch goarch {
	case "amd64":
		return uname == "x86_64" || uname == "amd64"
	case "arm64":
		return uname == "aarch64" || uname == "arm64"
	case "386":
		return uname == "i386" || uname == "i686"
	case "arm":
		return strings.HasPrefix(uname, "armv")
	default:
		return false
	}
}

func compatibleFFmpegSource(candidate, targetArch string) string {
	if candidate == "" || targetArch == "" {
		return ""
	}
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return ""
	}
	if !ffmpegArchMatches(runtime.GOARCH, targetArch) {
		return ""
	}
	return candidate
}

func provisionSSHConfig(user, password, privateKey string, timeout time.Duration) (*ssh.ClientConfig, error) {
	config := &ssh.ClientConfig{
		User:            user,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         timeout,
	}
	if privateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(strings.TrimSpace(privateKey)))
		if err != nil {
			return nil, fmt.Errorf("invalid ssh key: %w", err)
		}
		config.Auth = append(config.Auth, ssh.PublicKeys(signer))
	} else {
		config.Auth = append(config.Auth, ssh.Password(password))
	}
	return config, nil
}

func dialProvisionSSH(worker domain.Worker, password, privateKey string) (*ssh.Client, error) {
	config, err := provisionSSHConfig(worker.Config.SSHUser, password, privateKey, 15*time.Second)
	if err != nil {
		return nil, err
	}
	address := net.JoinHostPort(worker.Config.Host, strconv.Itoa(int(worker.Config.SSHPort)))
	return ssh.Dial("tcp", address, config)
}

func (s *ProvisioningService) runtimeCachePath(platform string) string {
	safe := regexp.MustCompile(`[^a-zA-Z0-9._-]+`).ReplaceAllString(platform, "_")
	safe = strings.Trim(safe, "._-")
	if safe == "" {
		safe = "default"
	}
	// The suffix invalidates archives cached before ffmpeg moved out of the
	// rootless Python runtime.
	return filepath.Join(s.keysDir, "runtime-cache", safe+"-python.tar")
}

func uploadRuntimeCache(worker domain.Worker, password, privateKey, home, cachePath string) error {
	file, err := os.Open(cachePath)
	if err != nil {
		return err
	}
	defer file.Close()
	client, err := dialProvisionSSH(worker, password, privateKey)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdin = file
	var stderr bytes.Buffer
	session.Stderr = &stderr
	command := "mkdir -p " + shellQuote(home+"/.local/kfarm") +
		" && tar -C " + shellQuote(home+"/.local/kfarm") + " -xf -"
	if err := session.Run(command); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return errors.New(detail)
	}
	return nil
}

func downloadRuntimeCache(worker domain.Worker, password, privateKey, home, cachePath string) error {
	dir := filepath.Dir(cachePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	client, err := dialProvisionSSH(worker, password, privateKey)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	tmp, err := os.CreateTemp(dir, ".runtime-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	var stderr bytes.Buffer
	session.Stdout = tmp
	session.Stderr = &stderr
	command := "tar -C " + shellQuote(home+"/.local/kfarm") + " -cf - runtime bin/python3"
	runErr := session.Run(command)
	closeErr := tmp.Close()
	if runErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = runErr.Error()
		}
		return errors.New(detail)
	}
	if closeErr != nil {
		return closeErr
	}
	info, err := os.Stat(tmpName)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New("runtime archive is empty")
	}
	if err := os.Chmod(tmpName, 0600); err != nil {
		return err
	}
	return os.Rename(tmpName, cachePath)
}

// normalizePrivateKey trims form input and guarantees the final newline that
// OpenSSH requires. Without it OpenSSH 10 fails with "error in libcrypto:
// unsupported" even though the key itself is valid.
func normalizePrivateKey(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	return trimmed + "\n"
}

// detectProvisioningTarget probes the remote account over SSH. A non-root user
// without usable privilege escalation gets a rootless install inside its home
// directory. If the requested storage path is not writable by that user, it is
// relocated under the home directory before Ansible runs.
func detectProvisioningTarget(worker domain.Worker, password, privateKey string) (provisioningTarget, error) {
	client, err := dialProvisionSSH(worker, password, privateKey)
	if err != nil {
		return provisioningTarget{}, fmt.Errorf("%w: %v", ErrFailedToConnectViaSSH, err)
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return provisioningTarget{}, fmt.Errorf("%w: %v", ErrFailedToConnectViaSSH, err)
	}
	defer session.Close()
	probe := `printf 'KFARM_UID=%s\n' "$(id -u)"
printf 'KFARM_HOME=%s\n' "$HOME"
printf 'KFARM_PLATFORM=%s-%s-%s\n' "$( . /etc/os-release >/dev/null 2>&1 || true; printf '%s-%s' "${ID:-linux}" "${VERSION_ID:-unknown}" )" "$(uname -s 2>/dev/null || echo Linux)" "$(uname -m 2>/dev/null || echo unknown)"
printf 'KFARM_ARCH=%s\n' "$(uname -m 2>/dev/null || echo unknown)"
if command -v sudo >/dev/null 2>&1; then
  printf 'KFARM_SUDO=1\n'
  if sudo -n true >/dev/null 2>&1; then printf 'KFARM_SUDO_NOPASS=1\n'; else printf 'KFARM_SUDO_NOPASS=0\n'; fi
else
  printf 'KFARM_SUDO=0\n'
  printf 'KFARM_SUDO_NOPASS=0\n'
fi
p=` + shellQuote(worker.Config.StoragePath) + `
if [ -z "$p" ]; then p="$HOME"; fi
case "$p" in /*) ;; *) p="$HOME/$p" ;; esac
while [ ! -e "$p" ] && [ "$p" != "/" ] && [ "$p" != "." ]; do p=$(dirname "$p"); done
if [ -n "$p" ] && [ -w "$p" ]; then printf 'KFARM_STORAGE_WRITABLE=1\n'; else printf 'KFARM_STORAGE_WRITABLE=0\n'; fi
`
	output, err := session.CombinedOutput(probe)
	if err != nil {
		return provisioningTarget{}, fmt.Errorf("%w: %v", ErrFailedToConnectViaSSH, err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "KFARM_") {
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	uid := values["KFARM_UID"]
	if uid == "" {
		return provisioningTarget{}, fmt.Errorf("%w: remote probe returned no uid", ErrFailedToConnectViaSSH)
	}
	home := strings.TrimRight(values["KFARM_HOME"], "/")
	if home == "" {
		home = "/home/" + worker.Config.SSHUser
	}
	storagePath := path.Clean(worker.Config.StoragePath)
	if storagePath == "" || storagePath == "." {
		storagePath = home + "/data/videos"
	}
	platform := values["KFARM_PLATFORM"]
	arch := values["KFARM_ARCH"]

	if uid == "0" {
		return provisioningTarget{Home: home, StoragePath: worker.Config.StoragePath, Platform: platform, Arch: arch}, nil
	}

	hasSudo := values["KFARM_SUDO"] == "1"
	sudoNoPass := values["KFARM_SUDO_NOPASS"] == "1"
	// Password auth can feed Ansible's become_password; key auth can only
	// escalate when passwordless sudo actually works.
	if hasSudo && (password != "" || sudoNoPass) {
		return provisioningTarget{Home: home, StoragePath: worker.Config.StoragePath, Platform: platform, Arch: arch}, nil
	}

	if values["KFARM_STORAGE_WRITABLE"] != "1" {
		storagePath = rootlessStoragePath(home, storagePath)
	}
	return provisioningTarget{Rootless: true, Home: home, StoragePath: storagePath, Platform: platform, Arch: arch}, nil
}

func rootlessStoragePath(home, configured string) string {
	home = strings.TrimRight(home, "/")
	if home == "" {
		home = "/tmp/kfarm"
	}
	clean := path.Clean("/" + strings.TrimSpace(configured))
	if clean == "/" || clean == "." {
		return home + "/data/videos"
	}
	if clean == home || strings.HasPrefix(clean, home+"/") {
		return clean
	}
	return home + clean
}

// inventory renders a YAML inventory understood by every supported Ansible version
func (s *ProvisioningService) inventory(worker domain.Worker, password, keyPath string, rootless bool, rootlessHome string) string {
	host := worker.Config.Host
	port := worker.Config.SSHPort
	user := worker.Config.SSHUser

	pythonInterpreter := "/usr/bin/python3"
	if rootless && rootlessHome != "" {
		pythonInterpreter = rootlessHome + "/.local/kfarm/bin/python3"
	}
	hostVars := []string{
		"      ansible_host: " + quote(host),
		fmt.Sprintf("      ansible_port: %d", port),
		"      ansible_user: " + quote(user),
		"      ansible_connection: ssh",
		"      ansible_python_interpreter: " + quote(pythonInterpreter),
		"      ansible_ssh_common_args: " + quote("-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=15"),
	}
	if keyPath != "" {
		hostVars = append(hostVars, "      ansible_ssh_private_key_file: "+quote(keyPath))
	} else {
		hostVars = append(hostVars, "      ansible_password: "+quote(password))
	}

	// A non-root login with sudo needs privilege escalation for the installation
	if user != "root" && !rootless {
		hostVars = append(hostVars, "      ansible_become: true")
		if keyPath == "" {
			hostVars = append(hostVars, "      ansible_become_password: "+quote(password))
		}
	}

	return "all:\n  hosts:\n    kfarm_target:\n" + strings.Join(hostVars, "\n") + "\n"
}

// caCertPath returns the coordinator certificate agents should trust
func (s *ProvisioningService) caCertPath() string {
	path := strings.TrimSpace(os.Getenv("KFARM_CA_CERT"))
	if path == "" {
		path = "/opt/kfarm-certs/cert.crt"
	}
	if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Size() > 0 {
		return path
	}
	return ""
}

// playbook renders the idempotent remote deployment
func (s *ProvisioningService) playbook(worker domain.Worker, agentPath, caCertPath string, signingSeed []byte, managedKeyLine, ffmpegSource string) string {
	envLines := []string{
		"KFARM_COORDINATOR_URL=" + shellQuote(s.coordinatorURL),
		fmt.Sprintf("KFARM_WORKER_ID=%d", worker.ID),
		"KFARM_WORKER_NAME=" + shellQuote(worker.Config.Name),
		"KFARM_SIGNING_KEY=" + hex.EncodeToString(signingSeed),
		"KFARM_STORAGE_PATH=" + shellQuote(worker.Config.StoragePath),
		fmt.Sprintf("KFARM_THREADS=%d", worker.Config.Threads),
		// One thread is one concurrent video download.
		fmt.Sprintf("KFARM_DOWNLOAD_THREADS=%d", worker.Config.Threads),
		fmt.Sprintf("KFARM_MIN_FREE_SPACE_GB=%d", worker.Config.MinFreeSpaceGB),
		"KFARM_KINESCOPE_BASE=" + shellQuote("https://kinescope.io"),
	}
	if caCertPath == "" {
		envLines = append(envLines, "KFARM_TLS_INSECURE="+shellQuote("1"))
	} else {
		envLines = append(envLines,
			"KFARM_TLS_INSECURE="+shellQuote("0"),
			"KFARM_COORDINATOR_CA="+shellQuote("/opt/kfarm/ca.crt"),
		)
	}
	if ffmpegSource != "" {
		envLines = append(envLines, "PATH=/opt/kfarm/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	}
	if s.agentProxy != "" {
		proxy := shellQuote(s.agentProxy)
		noProxy := shellQuote(s.agentNoProxy)
		envLines = append(envLines,
			"http_proxy="+proxy,
			"https_proxy="+proxy,
			"HTTP_PROXY="+proxy,
			"HTTPS_PROXY="+proxy,
			"no_proxy="+noProxy,
			"NO_PROXY="+noProxy,
		)
	}
	envFile := strings.Join(envLines, "\n") + "\n"

	caTask := ""
	if caCertPath != "" {
		caTask = `
    - name: Install the coordinator CA certificate
      copy:
        src: ` + quote(caCertPath) + `
        dest: /opt/kfarm/ca.crt
        mode: "0644"
`
	}

	mediaTask := `
    - name: Install optional media tools
      raw: >-
        command -v ffmpeg >/dev/null 2>&1 ||
        (command -v apt-get >/dev/null 2>&1 && DEBIAN_FRONTEND=noninteractive apt-get install -y ffmpeg ca-certificates) ||
        (command -v apk >/dev/null 2>&1 && apk add --no-cache ffmpeg ca-certificates) ||
        true
      args:
        executable: /bin/sh
      changed_when: false
`
	ffmpegTask := ""
	if ffmpegSource != "" {
		mediaTask = ""
		ffmpegTask = `
    - name: Ensure CA certificates for HTTPS media downloads
      raw: >-
        (test -s /etc/ssl/cert.pem || test -s /etc/ssl/certs/ca-certificates.crt) ||
        (command -v apt-get >/dev/null 2>&1 && apt-get update -y && DEBIAN_FRONTEND=noninteractive apt-get install -y ca-certificates) ||
        (command -v apk >/dev/null 2>&1 && apk add --no-cache ca-certificates) ||
        true
      args:
        executable: /bin/sh
      changed_when: false

    - name: Create the ffmpeg directory
      file:
        path: /opt/kfarm/bin
        state: directory
        owner: ` + quote(worker.Config.SSHUser) + `
        mode: "0755"

    - name: Install the bundled ffmpeg binary
      copy:
        src: ` + quote(ffmpegSource) + `
        dest: /opt/kfarm/bin/ffmpeg
        mode: "0755"
`
	}

	unit := `[Unit]
Description=KFARM remote video agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=/opt/kfarm/agent.env
ExecStart=/usr/bin/python3 /opt/kfarm/agent.py
Restart=always
RestartSec=5
User=` + worker.Config.SSHUser + `

[Install]
WantedBy=multi-user.target
`

	startBecome := ""
	if worker.Config.SSHUser != "root" {
		// The playbook escalates to root for installation. The fallback
		// nohup agent must still run as the SSH user, both for file
		// permissions and so the restart endpoint can manage it.
		startBecome = "\n      become_user: " + quote(worker.Config.SSHUser)
	}

	return `---
- name: Provision the KFARM worker agent
  hosts: all
  gather_facts: false
  tasks:
    - name: Ensure python3 is available for Ansible modules
      raw: >-
        command -v python3 >/dev/null 2>&1 ||
        (command -v apt-get >/dev/null 2>&1 && apt-get update -y && DEBIAN_FRONTEND=noninteractive apt-get install -y python3) ||
        (command -v apk >/dev/null 2>&1 && apk add --no-cache python3)
      args:
        executable: /bin/sh
      changed_when: false
` + mediaTask + `
    - name: Create the agent directory
      file:
        path: /opt/kfarm
        state: directory
        owner: ` + quote(worker.Config.SSHUser) + `
        mode: "0750"
` + ffmpegTask + `
    - name: Create the storage directory
      file:
        path: ` + quote(worker.Config.StoragePath) + `
        state: directory
        owner: ` + quote(worker.Config.SSHUser) + `
        mode: "0750"

    - name: Install the agent
      copy:
        src: ` + quote(agentPath) + `
        dest: /opt/kfarm/agent.py
        mode: "0755"

    - name: Install the agent crypto module
      copy:
        src: ` + quote(filepath.Join(filepath.Dir(agentPath), "kfarm_crypto.py")) + `
        dest: /opt/kfarm/kfarm_crypto.py
        mode: "0644"
` + caTask + `
    - name: Write the agent configuration
      copy:
        content: ` + quote(envFile) + `
        dest: /opt/kfarm/agent.env
        owner: ` + quote(worker.Config.SSHUser) + `
        mode: "0600"

    - name: Authorize the coordinator terminal key
      authorized_key:
        user: ` + quote(worker.Config.SSHUser) + `
        key: ` + quote(managedKeyLine) + `
        state: present
        manage_dir: true

    - name: Detect systemd
      stat:
        path: /run/systemd/system
      register: kfarm_systemd

    - name: Install the systemd unit
      copy:
        content: ` + quote(unit) + `
        dest: /etc/systemd/system/kfarm-agent.service
        mode: "0644"
      when: kfarm_systemd.stat.exists

    - name: Restart the agent service
      systemd:
        name: kfarm-agent
        state: restarted
        enabled: true
        daemon_reload: true
      when: kfarm_systemd.stat.exists

    - name: Stop an existing agent process
      shell: |
        pkill -f '/opt/kfarm/agent[.]py' || true
        sleep 2
        pkill -9 -f '/opt/kfarm/agent[.]py' || true
      changed_when: false
      when: not kfarm_systemd.stat.exists

    - name: Ensure the agent log is writable
      file:
        path: /opt/kfarm/agent.log
        state: touch
        owner: ` + quote(worker.Config.SSHUser) + `
        mode: "0640"

    - name: Start the agent without systemd` + startBecome + `
      shell: |
        cd /opt/kfarm
        set -a
        . /opt/kfarm/agent.env
        set +a
        nohup /usr/bin/python3 /opt/kfarm/agent.py >> /opt/kfarm/agent.log 2>&1 < /dev/null &
      changed_when: true
      when: not kfarm_systemd.stat.exists
`
}

// rootlessPlaybook renders a self-contained installation for SSH users without
// root or sudo. Python is downloaded with apt-get and unpacked into the user's
// home directory, while ffmpeg is copied from the coordinator image, so no
// system packages or systemd are required.
func (s *ProvisioningService) rootlessPlaybook(worker domain.Worker, agentPath, caCertPath string, signingSeed []byte, managedKeyLine string, hasCA bool, home, ffmpegSource string) string {
	home = strings.TrimRight(home, "/")
	envLines := []string{
		"KFARM_COORDINATOR_URL=" + shellQuote(s.coordinatorURL),
		fmt.Sprintf("KFARM_WORKER_ID=%d", worker.ID),
		"KFARM_WORKER_NAME=" + shellQuote(worker.Config.Name),
		"KFARM_SIGNING_KEY=" + hex.EncodeToString(signingSeed),
		"KFARM_STORAGE_PATH=" + shellQuote(worker.Config.StoragePath),
		fmt.Sprintf("KFARM_THREADS=%d", worker.Config.Threads),
		fmt.Sprintf("KFARM_DOWNLOAD_THREADS=%d", worker.Config.Threads),
		fmt.Sprintf("KFARM_MIN_FREE_SPACE_GB=%d", worker.Config.MinFreeSpaceGB),
		"KFARM_KINESCOPE_BASE=" + shellQuote("https://kinescope.io"),
	}
	if hasCA {
		envLines = append(envLines,
			"KFARM_TLS_INSECURE="+shellQuote("0"),
			`KFARM_COORDINATOR_CA="$HOME/.local/kfarm/ca.crt"`,
		)
	} else {
		envLines = append(envLines, "KFARM_TLS_INSECURE="+shellQuote("1"))
	}
	if s.agentProxy != "" {
		proxy := shellQuote(s.agentProxy)
		noProxy := shellQuote(s.agentNoProxy)
		envLines = append(envLines,
			"http_proxy="+proxy,
			"https_proxy="+proxy,
			"HTTP_PROXY="+proxy,
			"HTTPS_PROXY="+proxy,
			"no_proxy="+noProxy,
			"NO_PROXY="+noProxy,
		)
	}
	envFile := strings.Join(envLines, "\n") + "\n"

	runtimeCheck := `[ ! -x "$RUNTIME/usr/bin/python3.12" ]`
	runtimePackages := "python3 python3.12 ca-certificates"
	if ffmpegSource == "" {
		runtimeCheck += ` || [ ! -x "$RUNTIME/usr/bin/ffmpeg" ]`
		runtimePackages += " ffmpeg"
	}
	bootstrap := `set -eu
KFARM_DIR="$HOME/.local/kfarm"
RUNTIME="$KFARM_DIR/runtime"
mkdir -p "$KFARM_DIR/bin"

if ` + runtimeCheck + `; then
  APT="$KFARM_DIR/apt"
  mkdir -p "$APT/cache/archives/partial" "$APT/state/lists/partial" "$APT/etc/sources.list.d"
  if [ -f /etc/apt/sources.list ]; then cp /etc/apt/sources.list "$APT/etc/sources.list"; fi
  if [ -d /etc/apt/sources.list.d ]; then cp /etc/apt/sources.list.d/* "$APT/etc/sources.list.d/" 2>/dev/null || true; fi
  if [ -f /var/lib/dpkg/status ]; then cp /var/lib/dpkg/status "$APT/status"; else : > "$APT/status"; fi
  APT_OPTS="-o Dir::State=$APT/state -o Dir::State::status=$APT/status -o Dir::Etc=$APT/etc -o Dir::Cache=$APT/cache -o Debug::NoLocking=1"
  apt-get $APT_OPTS update
  DEBIAN_FRONTEND=noninteractive apt-get $APT_OPTS --download-only install -y --no-install-recommends ` + runtimePackages + `
  mkdir -p "$RUNTIME"
  for deb in "$APT/cache/archives"/*.deb; do
    [ -e "$deb" ] || continue
    dpkg-deb -x "$deb" "$RUNTIME"
  done
fi

CA_BUNDLE="$KFARM_DIR/ca-bundle.pem"
if [ ! -s "$CA_BUNDLE" ] && [ -d "$RUNTIME/usr/share/ca-certificates/mozilla" ]; then
  cat "$RUNTIME"/usr/share/ca-certificates/mozilla/*.crt > "$CA_BUNDLE"
  chmod 0644 "$CA_BUNDLE"
fi

cat > "$KFARM_DIR/bin/python3" <<'KFARM_RUN'
#!/bin/sh
R="$HOME/.local/kfarm/runtime"
if [ -x "$R/usr/bin/python3.12" ]; then
  LD=""
  for d in "$R"/usr/lib/*-linux-gnu "$R"/usr/lib/*-linux-gnu/* "$R"/lib/*-linux-gnu "$R"/lib/*-linux-gnu/*; do
    [ -d "$d" ] && LD="$LD$d:"
  done
  export LD_LIBRARY_PATH="${LD}${LD_LIBRARY_PATH:-}"
  export PYTHONHOME="$R/usr"
  export PATH="$HOME/.local/kfarm/bin:$R/usr/bin:$PATH"
  if [ -s "$HOME/.local/kfarm/ca-bundle.pem" ]; then
    export SSL_CERT_FILE="$HOME/.local/kfarm/ca-bundle.pem"
  fi
  PY="$R/usr/bin/python3.12"
else
  PY="$(command -v python3)"
fi
exec "$PY" "$@"
KFARM_RUN
chmod 0755 "$KFARM_DIR/bin/python3"
`
	encoded := base64.StdEncoding.EncodeToString([]byte(bootstrap))
	agentDest := home + "/.local/kfarm/agent.py"
	cryptoDest := home + "/.local/kfarm/kfarm_crypto.py"
	envDest := home + "/.local/kfarm/agent.env"
	runWrapper := home + "/.local/kfarm/bin/python3"
	caDest := home + "/.local/kfarm/ca.crt"

	caTask := ""
	if hasCA {
		caTask = `
    - name: Install the coordinator CA certificate
      copy:
        src: ` + quote(caCertPath) + `
        dest: ` + quote(caDest) + `
        mode: "0644"
`
	}

	ffmpegTask := ""
	if ffmpegSource != "" {
		ffmpegTask = `
    - name: Install the bundled ffmpeg binary
      copy:
        src: ` + quote(ffmpegSource) + `
        dest: ` + quote(home+"/.local/kfarm/bin/ffmpeg") + `
        mode: "0755"
`
	}

	stopPattern := shellQuote(home + "/.local/kfarm/agent[.]py")
	return `---
- name: Provision the KFARM worker agent without root
  hosts: all
  gather_facts: false
  tasks:
    - name: Bootstrap the rootless runtime
      raw: echo '` + encoded + `' | base64 -d | /bin/sh
      changed_when: true

    - name: Create the agent directory
      file:
        path: ` + quote(home+"/.local/kfarm") + `
        state: directory
        mode: "0750"

    - name: Create the storage directory
      file:
        path: ` + quote(worker.Config.StoragePath) + `
        state: directory
        mode: "0750"

    - name: Install the agent
      copy:
        src: ` + quote(agentPath) + `
        dest: ` + quote(agentDest) + `
        mode: "0755"

    - name: Install the agent crypto module
      copy:
        src: ` + quote(filepath.Join(filepath.Dir(agentPath), "kfarm_crypto.py")) + `
        dest: ` + quote(cryptoDest) + `
        mode: "0644"
` + ffmpegTask + caTask + `
    - name: Write the agent configuration
      copy:
        content: ` + quote(envFile) + `
        dest: ` + quote(envDest) + `
        mode: "0600"

    - name: Authorize the coordinator terminal key
      authorized_key:
        user: ` + quote(worker.Config.SSHUser) + `
        key: ` + quote(managedKeyLine) + `
        state: present
        manage_dir: true

    - name: Stop an existing agent process
      shell: |
        pkill -f ` + stopPattern + ` || true
        sleep 2
        pkill -9 -f ` + stopPattern + ` || true
      changed_when: false

    - name: Start the agent without systemd
      shell: |
        cd ` + shellQuote(home+"/.local/kfarm") + `
        set -a
        . ` + shellQuote(envDest) + `
        set +a
        nohup ` + shellQuote(runWrapper) + ` ` + shellQuote(agentDest) + ` >> ` + shellQuote(home+"/.local/kfarm/agent.log") + ` 2>&1 < /dev/null &
      changed_when: true
`
}

// quote returns a YAML-safe scalar
func quote(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

// shellQuote returns a POSIX single-quoted value
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// isProvisioningContextError reports whether the caller went away
func isProvisioningContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
