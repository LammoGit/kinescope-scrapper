package services

import (
	"context"
	st "coordinator/internal/storage"
	"coordinator/internal/utility"
	"coordinator/pkg/sse"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/povsister/scp"
	"golang.org/x/crypto/ssh"
)

// Errors
var (
	ErrEmptyCoordinatorPublicKey = utility.NewInternalError("coordinator key mustn't be empty")
	ErrFailedToConnectViaSSH     = utility.NewConflictError("failed to connect via ssh using provided data")
	ErrFailedToEstablishSession  = utility.NewInternalError("failed to establish an ssh session")
	ErrFailedToGenerateSSHKeys   = utility.NewInternalError("failed to generate keys")
	ErrFailedToSaveKey           = utility.NewInternalError("failed to save generated keys")
	ErrFailedToAddTrusted        = utility.NewInternalError("faield to add coordinator as a trusted client on the worker")
	ErrFailedToConnectViaSCP     = utility.NewConflictError("failed to connect via scp using provided data")
	ErrFailedToStartAgent        = utility.NewInternalError("failed to start an agent on the worker")
	ErrFailedToAddRBin           = utility.NewInternalError("failed to restrict available binaries")
	ErrFailedToWriteAgentConfig  = utility.NewInternalError("failed to write agent configuration")
	ErrWorkerHostKeyIsEmpty      = utility.NewInternalError("worker doesn't have an ssh host key")
)

// ProvisionConfig describes a worker that must be prepared and started
type ProvisionConfig struct {
	WorkerID       int
	Name           string
	CoordinatorURL string
	Host           string
	SSHPort        uint16
	SSHUser        string
	Password       string
	SSHKey         string
	StoragePath    string
	Threads        int
	MinFreeSpaceGB int
	CAFile         string
}

// ProvisionResult contains everything needed to launch the agent later
type ProvisionResult struct {
	SignatureKey ed25519.PublicKey
	HostKey      ed25519.PublicKey
	ConfigPath   string
	BinaryPath   string
	LogPath      string
}

type agentConfig struct {
	AgentName      string  `json:"agent_name"`
	WorkerID       int     `json:"worker_id"`
	CoordinatorURL string  `json:"coordinator_url"`
	APIKeyFile     string  `json:"api_key_file"`
	CAFile         string  `json:"ca_file"`
	StoragePath    string  `json:"storage_path"`
	Threads        int     `json:"threads"`
	MinFreeSpaceGB int     `json:"min_free_space_gb"`
	Heartbeat      float64 `json:"heartbeat_interval"`
	Progress       float64 `json:"progress_interval"`
}

// ProvisioningService installs the worker key on a remote host over SSH
type ProvisioningService struct {
	pubKey string
}

// NewProvisioningService creates a new ProvisioningService
func NewProvisioningService(_ context.Context, _ *sse.Hub, _ st.Storage, pubKey string) (*ProvisioningService, error) {
	if pubKey == "" {
		return nil, ErrEmptyCoordinatorPublicKey
	}

	return &ProvisioningService{
		pubKey: pubKey,
	}, nil
}

// Setup prepares the worker over SSH and writes the agent key and configuration.
func (s *ProvisioningService) Setup(ctx context.Context, cfg ProvisionConfig) (ProvisionResult, error) {
	slog.Info("Starting provisioning")
	if err := ctx.Err(); err != nil {
		slog.Error("Context exited provisioning", "error", err)
		return ProvisionResult{}, err
	}

	// Generate the key the agent uses to sign coordinator requests.
	signingPub, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		slog.Error("Failed to generate signing ed25519 keypair", "error", err)
		return ProvisionResult{}, ErrFailedToGenerateSSHKeys
	}

	// Capture the worker's SSH server host key during handshake
	var workerHostKey ed25519.PublicKey
	hostKeyCallback := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if cryptoKey, ok := key.(ssh.CryptoPublicKey); ok {
			if edPub, ok := cryptoKey.CryptoPublicKey().(ed25519.PublicKey); ok {
				workerHostKey = edPub
			}
		}
		return nil
	}

	// Connect via SSH
	slog.Info("Starting SSH connection")
	config := &ssh.ClientConfig{
		User:              cfg.SSHUser,
		Auth:              []ssh.AuthMethod{ssh.Password(cfg.Password)},
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		HostKeyCallback:   hostKeyCallback,
		Timeout:           10 * time.Second,
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.SSHPort)))
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		slog.Error("Failed to connect via SSH", "addr", addr, "error", err)
		return ProvisionResult{}, ErrFailedToConnectViaSSH
	}
	defer client.Close()

	if len(workerHostKey) == 0 {
		slog.Error("Worker did not present an ed25519 host key", "addr", addr)
		return ProvisionResult{}, ErrFailedToGenerateSSHKeys
	}

	// Generate a ed25519 keypair for the coordinator to access this worker
	slog.Info("Generating worker-specific coordinator SSH keypair")
	pubKey, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		slog.Error("Failed to generate ed25519 keypair", "error", err)
		return ProvisionResult{}, ErrFailedToGenerateSSHKeys
	}

	pemBlock, err := ssh.MarshalPrivateKey(privKey, fmt.Sprintf("scrappy-worker-%s", cfg.Host))
	if err != nil {
		slog.Error("Failed to marshal private key to OpenSSH PEM", "error", err)
		return ProvisionResult{}, ErrFailedToGenerateSSHKeys
	}

	if err := os.MkdirAll(filepath.Dir(cfg.SSHKey), 0700); err != nil {
		slog.Error("Failed to create key directory", "path", cfg.SSHKey, "error", err)
		return ProvisionResult{}, ErrFailedToSaveKey
	}

	if err := os.WriteFile(cfg.SSHKey, pem.EncodeToMemory(pemBlock), 0600); err != nil {
		slog.Error("Failed to write worker-specific private key", "path", cfg.SSHKey, "error", err)
		return ProvisionResult{}, ErrFailedToSaveKey
	}

	sshPubKey, err := ssh.NewPublicKey(pubKey)
	if err != nil {
		slog.Error("Failed to convert public key to SSH format", "error", err)
		return ProvisionResult{}, ErrFailedToGenerateSSHKeys
	}
	authorizedKeyLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPubKey)))

	// Add the worker-specific coordinator public key to worker's authorized_keys
	authSession, err := client.NewSession()
	if err != nil {
		slog.Error("Failed to create auth session", "error", err)
		return ProvisionResult{}, ErrFailedToEstablishSession
	}
	defer authSession.Close()

	cmd := fmt.Sprintf(
		`mkdir -p ~/.ssh && chmod 700 ~/.ssh && touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys && grep -qxF %q ~/.ssh/authorized_keys || echo %q >> ~/.ssh/authorized_keys`,
		authorizedKeyLine,
		authorizedKeyLine,
	)

	if out, err := authSession.CombinedOutput(cmd); err != nil {
		slog.Error("Failed to add coordinator's key to trusted", "error", err, "output", string(out))
		return ProvisionResult{}, ErrFailedToAddTrusted
	}

	// Restrict available binaries
	rbinSession, err := client.NewSession()
	if err != nil {
		slog.Error("Failed to create auth session", "error", err)
		return ProvisionResult{}, ErrFailedToEstablishSession
	}
	defer rbinSession.Close()

	cmd = `
mkdir -p ~/rbin && \
ln -sf /bin/ls ~/rbin/ls && \
ln -sf /bin/cat ~/rbin/cat && \
ln -sf /bin/clear ~/rbin/clear && \
ln -sf /bin/grep ~/rbin/grep && \
ln -sf /usr/bin/tail ~/rbin/tail && \
ln -sf /bin/df ~/rbin/df
`

	if out, err := rbinSession.CombinedOutput(cmd); err != nil {
		slog.Error("Failed to create a folder for restricted binaries", "error", err, "output", string(out))
		return ProvisionResult{}, ErrFailedToAddRBin
	}

	// Upload agent binary
	scpClient, err := scp.NewClientFromExistingSSH(client, &scp.ClientOption{})
	if err != nil {
		slog.Error("Failed to connect via SCP", "error", err)
		return ProvisionResult{}, ErrFailedToConnectViaSCP
	}
	defer scpClient.Close()

	homeSession, err := client.NewSession()
	if err != nil {
		return ProvisionResult{}, ErrFailedToEstablishSession
	}
	homeOut, err := homeSession.Output("echo $HOME")
	homeSession.Close()
	if err != nil {
		slog.Error("Failed to resolve remote HOME", "error", err)
		return ProvisionResult{}, ErrFailedToEstablishSession
	}

	home := strings.TrimSpace(string(homeOut))
	remoteDir := filepath.ToSlash(filepath.Join(home, ".local", "bin"))
	configDir := filepath.ToSlash(filepath.Join(home, ".config", "scrappy"))
	remoteBinary := filepath.ToSlash(filepath.Join(remoteDir, "agent"))
	configPath := filepath.ToSlash(filepath.Join(configDir, "agent.json"))
	keyPath := filepath.ToSlash(filepath.Join(configDir, "worker.key"))
	caPath := filepath.ToSlash(filepath.Join(configDir, "ca.crt"))
	logPath := filepath.ToSlash(filepath.Join(configDir, "agent.log"))
	storagePath := strings.TrimRight(cfg.StoragePath, "/") + "/"

	prepSession, err := client.NewSession()
	if err != nil {
		return ProvisionResult{}, ErrFailedToEstablishSession
	}
	if prepOut, err := prepSession.CombinedOutput(fmt.Sprintf("mkdir -p %q %q %q", remoteDir, configDir, storagePath)); err != nil {
		prepSession.Close()
		slog.Error("Failed to create remote directories", "error", err, "output", string(prepOut))
		return ProvisionResult{}, fmt.Errorf("failed to create remote dirs: %w", err)
	}
	prepSession.Close()

	err = scpClient.CopyFileToRemote("./agent", remoteBinary, &scp.FileTransferOption{
		Context:      ctx,
		PreserveProp: true,
	})
	if err != nil {
		slog.Error("Failed to upload agent binary", "error", err)
		return ProvisionResult{}, fmt.Errorf("failed to upload agent binary: %w", err)
	}

	// Write the signing key and configuration with owner-only permissions.
	keyDER, err := x509.MarshalPKCS8PrivateKey(signingKey)
	if err != nil {
		slog.Error("Failed to marshal signing key", "error", err)
		return ProvisionResult{}, ErrFailedToGenerateSSHKeys
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := writeRemoteFile(client, keyPath, keyPEM); err != nil {
		slog.Error("Failed to write signing key", "error", err)
		return ProvisionResult{}, ErrFailedToSaveKey
	}

	configCA := ""
	if cfg.CAFile != "" {
		caData, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			slog.Error("Failed to read coordinator CA file", "path", cfg.CAFile, "error", err)
			return ProvisionResult{}, ErrFailedToWriteAgentConfig
		}
		if err := writeRemoteFile(client, caPath, caData); err != nil {
			slog.Error("Failed to write CA file", "error", err)
			return ProvisionResult{}, ErrFailedToWriteAgentConfig
		}
		configCA = caPath
	}

	agentCfg := agentConfig{
		AgentName:      cfg.Name,
		WorkerID:       cfg.WorkerID,
		CoordinatorURL: strings.TrimRight(cfg.CoordinatorURL, "/"),
		APIKeyFile:     keyPath,
		CAFile:         configCA,
		StoragePath:    storagePath,
		Threads:        cfg.Threads,
		MinFreeSpaceGB: cfg.MinFreeSpaceGB,
		Heartbeat:      10,
		Progress:       5,
	}
	configData, err := json.MarshalIndent(agentCfg, "", "  ")
	if err != nil {
		slog.Error("Failed to marshal agent config", "error", err)
		return ProvisionResult{}, ErrFailedToWriteAgentConfig
	}
	if err := writeRemoteFile(client, configPath, configData); err != nil {
		slog.Error("Failed to write agent config", "error", err)
		return ProvisionResult{}, ErrFailedToWriteAgentConfig
	}

	return ProvisionResult{
		SignatureKey: signingPub,
		HostKey:      workerHostKey,
		ConfigPath:   configPath,
		BinaryPath:   remoteBinary,
		LogPath:      logPath,
	}, nil
}

// Start launches the previously configured agent on the worker.
func (s *ProvisioningService) Start(ctx context.Context, cfg ProvisionConfig, result ProvisionResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(result.HostKey) == 0 {
		return ErrWorkerHostKeyIsEmpty
	}

	keyBytes, err := os.ReadFile(cfg.SSHKey)
	if err != nil {
		slog.Error("Failed to read worker SSH key", "path", cfg.SSHKey, "error", err)
		return ErrFailedToConnectViaSSH
	}
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err != nil {
		slog.Error("Failed to parse worker SSH key", "error", err)
		return ErrFailedToConnectViaSSH
	}

	hostKey, err := ssh.NewPublicKey(result.HostKey)
	if err != nil {
		slog.Error("Failed to convert worker host key", "error", err)
		return ErrWorkerHostKeyIsEmpty
	}

	clientConfig := &ssh.ClientConfig{
		User:              cfg.SSHUser,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		HostKeyCallback:   ssh.FixedHostKey(hostKey),
		Timeout:           10 * time.Second,
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.SSHPort)))
	client, err := ssh.Dial("tcp", addr, clientConfig)
	if err != nil {
		slog.Error("Failed to connect via SSH to start agent", "addr", addr, "error", err)
		return ErrFailedToConnectViaSSH
	}
	defer client.Close()

	// Make the binary executable in a separate session. The launch command must
	// stay a single background command, otherwise bash keeps waiting for the
	// whole `chmod && agent &` list and the SSH session never closes.
	chmodSession, err := client.NewSession()
	if err != nil {
		return ErrFailedToEstablishSession
	}
	if out, chmodErr := chmodSession.CombinedOutput(fmt.Sprintf("chmod +x %q", result.BinaryPath)); chmodErr != nil {
		chmodSession.Close()
		slog.Error("Failed to make agent executable", "error", chmodErr, "output", string(out))
		return ErrFailedToStartAgent
	}
	chmodSession.Close()

	launcher := "nohup"
	detached := false
	probeSession, err := client.NewSession()
	if err == nil {
		if out, cmdErr := probeSession.Output("command -v setsid"); cmdErr == nil {
			if path := strings.TrimSpace(string(out)); path != "" {
				launcher = path
				// util-linux setsid can fork and return immediately. BusyBox
				// setsid does not support -f, but its shell exits on its own.
				checkSession, checkErr := client.NewSession()
				if checkErr == nil {
					if _, err := checkSession.Output(path + " -f true"); err == nil {
						detached = true
					}
					checkSession.Close()
				}
			}
		}
		probeSession.Close()
	}

	runSession, err := client.NewSession()
	if err != nil {
		return ErrFailedToEstablishSession
	}
	defer runSession.Close()

	launch := launcher
	if detached {
		launch += " -f"
	}
	runCmd := fmt.Sprintf(
		`PYTHONUNBUFFERED=1 %s %q --config %q >> %q 2>&1 < /dev/null`,
		launch,
		result.BinaryPath,
		result.ConfigPath,
		result.LogPath,
	)
	if !detached {
		runCmd += " &"
	}
	if err := runSession.Run(runCmd); err != nil {
		slog.Error("Failed to start agent", "error", err)
		return ErrFailedToStartAgent
	}

	return nil
}

// writeRemoteFile writes data to a remote file with owner-only permissions.
func writeRemoteFile(client *ssh.Client, path string, data []byte) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	encoded := base64.StdEncoding.EncodeToString(data)
	cmd := fmt.Sprintf(
		"mkdir -p %q && printf %%s %s | base64 -d > %q && chmod 600 %q",
		filepath.Dir(path),
		encoded,
		path,
		path,
	)
	out, err := session.CombinedOutput(cmd)
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
