package services

import (
	"context"
	"coordinator/internal/domain"
	st "coordinator/internal/storage"
	"coordinator/internal/utility"
	"coordinator/pkg/sse"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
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
)

// ProvisioningService deploys the worker agent over Ansible
type ProvisioningService struct {
	coordinatorURL string
	keysDir        string
	agentSource    string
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

// NewProvisioningService creates a new ProvisioningService
func NewProvisioningService(_ context.Context, _ *sse.Hub, _ st.Storage, pubKey string) (*ProvisioningService, error) {
	if pubKey == "" {
		return nil, ErrEmptyCoordinatorPublicKey
	}

	coordinatorURL := strings.TrimSpace(os.Getenv("COORDINATOR_PUBLIC_URL"))
	if coordinatorURL == "" {
		domainName := strings.TrimSpace(os.Getenv("DOMAIN"))
		if domainName == "" {
			domainName = "localhost"
		}
		coordinatorURL = "https://" + domainName + ":9000"
	}

	return &ProvisioningService{
		coordinatorURL: strings.TrimRight(coordinatorURL, "/"),
		keysDir:        "/keys",
		agentSource:    resolveAgentSource(),
	}, nil
}

// Setup provisions the worker over Ansible and returns the managed SSH key path
// The managed key is authorized on the host so the web terminal works later
func (s *ProvisioningService) Setup(ctx context.Context, worker domain.Worker, signingSeed []byte, sshPassword, userPrivateKey string) (string, error) {
	if sshPassword == "" && userPrivateKey == "" {
		return "", ErrMissingSSHCredentials
	}
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		slog.Error("ansible-playbook is missing", "error", err)
		return "", ErrAnsibleNotAvailable
	}
	if len(signingSeed) != ed25519.SeedSize {
		return "", ErrFailedToGenerateSSHKeys
	}

	managedKeyPath, managedKeyLine, err := s.createManagedKey(worker)
	if err != nil {
		return "", err
	}

	workDir, err := os.MkdirTemp("", fmt.Sprintf("kfarm-provision-%d-", worker.ID))
	if err != nil {
		slog.Error("Failed to create provisioning directory", "error", err)
		return "", utility.NewInternalError("failed to create a provisioning directory")
	}
	defer os.RemoveAll(workDir)

	if s.agentSource == "" {
		slog.Error("Worker agent source is missing")
		return "", ErrAgentSourceUnavailable
	}
	agentPath, err := filepath.Abs(s.agentSource)
	if err != nil {
		slog.Error("Failed to resolve the agent path", "error", err)
		return "", ErrAgentSourceUnavailable
	}
	if info, err := os.Stat(agentPath); err != nil || info.IsDir() {
		slog.Error("Worker agent source is not readable", "path", agentPath, "error", err)
		return "", ErrAgentSourceUnavailable
	}
	caCertPath := s.caCertPath()

	keyPath := ""
	if userPrivateKey != "" {
		keyPath = filepath.Join(workDir, "provision_key")
		if err := os.WriteFile(keyPath, []byte(userPrivateKey), 0600); err != nil {
			slog.Error("Failed to write the provided private key", "error", err)
			return "", ErrFailedToSaveKey
		}
	}

	inventoryPath := filepath.Join(workDir, "inventory.yml")
	if err := os.WriteFile(inventoryPath, []byte(s.inventory(worker, sshPassword, keyPath)), 0600); err != nil {
		slog.Error("Failed to write the Ansible inventory", "error", err)
		return "", utility.NewInternalError("failed to write the ansible inventory")
	}

	playbookPath := filepath.Join(workDir, "playbook.yml")
	if err := os.WriteFile(playbookPath, []byte(s.playbook(worker, agentPath, caCertPath, signingSeed, managedKeyLine)), 0600); err != nil {
		slog.Error("Failed to write the Ansible playbook", "error", err)
		return "", utility.NewInternalError("failed to write the ansible playbook")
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
		return "", fmt.Errorf("%w: %s", ErrProvisioningFailed, tail)
	}

	slog.Info("Ansible provisioning finished", "workerID", worker.ID, "host", worker.Config.Host)
	return managedKeyPath, nil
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

// inventory renders a YAML inventory understood by every supported Ansible version
func (s *ProvisioningService) inventory(worker domain.Worker, password, keyPath string) string {
	host := worker.Config.Host
	port := worker.Config.SSHPort
	user := worker.Config.SSHUser

	hostVars := []string{
		"      ansible_host: " + quote(host),
		fmt.Sprintf("      ansible_port: %d", port),
		"      ansible_user: " + quote(user),
		"      ansible_connection: ssh",
		"      ansible_python_interpreter: /usr/bin/python3",
		"      ansible_ssh_common_args: " + quote("-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=15"),
	}
	if keyPath != "" {
		hostVars = append(hostVars, "      ansible_ssh_private_key_file: "+quote(keyPath))
	} else {
		hostVars = append(hostVars, "      ansible_password: "+quote(password))
	}

	// A non-root login needs privilege escalation for the installation
	if user != "root" {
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
func (s *ProvisioningService) playbook(worker domain.Worker, agentPath, caCertPath string, signingSeed []byte, managedKeyLine string) string {
	envLines := []string{
		"KFARM_COORDINATOR_URL=" + shellQuote(s.coordinatorURL),
		fmt.Sprintf("KFARM_WORKER_ID=%d", worker.ID),
		"KFARM_WORKER_NAME=" + shellQuote(worker.Config.Name),
		"KFARM_SIGNING_KEY=" + hex.EncodeToString(signingSeed),
		"KFARM_STORAGE_PATH=" + shellQuote(worker.Config.StoragePath),
		fmt.Sprintf("KFARM_THREADS=%d", worker.Config.Threads),
		fmt.Sprintf("KFARM_MIN_FREE_SPACE_GB=%d", worker.Config.MinFreeSpaceGB),
		"KFARM_KINESCOPE_BASE=" + shellQuote("https://kinescope.io"),
	}
	if caCertPath == "" {
		envLines = append(envLines, "KFARM_TLS_INSECURE="+shellQuote("1"))
	} else {
		envLines = append(envLines,
			"KFARM_TLS_INSECURE="+shellQuote("0"),
			"SSL_CERT_FILE="+shellQuote("/opt/kfarm/ca.crt"),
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

    - name: Install optional media tools
      raw: >-
        command -v ffmpeg >/dev/null 2>&1 ||
        (command -v apt-get >/dev/null 2>&1 && DEBIAN_FRONTEND=noninteractive apt-get install -y ffmpeg ca-certificates) ||
        (command -v apk >/dev/null 2>&1 && apk add --no-cache ffmpeg ca-certificates) ||
        true
      args:
        executable: /bin/sh
      changed_when: false

    - name: Create the agent directory
      file:
        path: /opt/kfarm
        state: directory
        owner: ` + quote(worker.Config.SSHUser) + `
        mode: "0750"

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
      shell: pkill -f '/opt/kfarm/agent[.]py' || true
      changed_when: false
      when: not kfarm_systemd.stat.exists

    - name: Start the agent without systemd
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
