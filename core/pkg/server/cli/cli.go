package cli

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/EikenDram/res-remote/core/pkg/server/app"
	"github.com/EikenDram/res-remote/core/pkg/server/infra/adapters"
	"github.com/EikenDram/res-remote/core/pkg/server/infra/gitops"
	"github.com/EikenDram/res-remote/core/pkg/server/infra/registry"
	"github.com/EikenDram/res-remote/core/pkg/server/infra/tmuxbridge"
	"github.com/EikenDram/res-remote/core/pkg/server/model"
	serverexchange "github.com/EikenDram/res-remote/core/pkg/server/exchange"
	"github.com/EikenDram/res-remote/core/pkg/transport"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Addr         string `yaml:"addr"`
	Cert         string `yaml:"cert"`
	Key          string `yaml:"key"`
	CA           string `yaml:"ca"`
	Projects     string `yaml:"projects"`
	RegistryPath string `yaml:"registry_path"`
	AdaptersDir  string `yaml:"adapters_dir"`
	ReposPath    string `yaml:"repos_path"`
	Verbose      bool   `yaml:"verbose"`
}

//go:embed adapters/claude-code.json
var claudeAdapterJSON []byte

// fileStore wraps registry.Load/Save as an app.RegistryStore.
type fileStore struct{ path string }

func (s fileStore) Load() (*model.Registry, error) { return registry.Load(s.path) }
func (s fileStore) Save(r *model.Registry) error   { return registry.Save(s.path, r) }

// Execute runs the res-remote root command.
func Execute() error {
	root := &cobra.Command{
		Use:   "res-remote",
		Short: "res-remote VPS server",
		RunE:  serve,
	}

	initCmd := &cobra.Command{
		Use:   "init <hostname>",
		Short: "Generate the private CA, issue the server cert, and write config",
		Args:  cobra.ExactArgs(1),
		RunE:  initServer,
	}
	initCmd.Flags().String("out-dir", "server", "directory to write certs and config.yaml")

	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the QUIC listener, session registry, tmux bridge, and git endpoints",
		RunE:  serve,
	}
	serveCmd.Flags().String("config", "config.yaml", "path to config file")

	clientCmd := &cobra.Command{
		Use:   "client <name>",
		Short: "Generate a cert bundle for a named device",
		Args:  cobra.ExactArgs(1),
		RunE:  client,
	}
	clientCmd.Flags().String("clients-dir", "clients", "root directory to store client bundles under")

	root.AddCommand(initCmd, clientCmd, serveCmd)
	return root.Execute()
}

func initServer(cmd *cobra.Command, args []string) error {
	outDir, _ := cmd.Flags().GetString("out-dir")
	hostname := args[0]
	if err := os.MkdirAll(outDir, 0700); err != nil {
		return err
	}

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("gen CA key: %w", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "res-remote-ca"},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return fmt.Errorf("create CA cert: %w", err)
	}
	caCert, _ := x509.ParseCertificate(caDER)

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("gen server key: %w", err)
	}
	srvTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "res-remote-server"},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvTemplate.DNSNames = []string{hostname}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTemplate, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		return fmt.Errorf("create server cert: %w", err)
	}

	if err := writePEM(filepath.Join(outDir, "ca.crt"), "CERTIFICATE", caDER); err != nil {
		return err
	}
	if err := writeKeyPEM(filepath.Join(outDir, "ca.key"), caKey); err != nil {
		return err
	}
	if err := writePEM(filepath.Join(outDir, "server.crt"), "CERTIFICATE", srvDER); err != nil {
		return err
	}
	if err := writeKeyPEM(filepath.Join(outDir, "server.key"), srvKey); err != nil {
		return err
	}

	cfg := Config{
		Addr:         ":7777",
		Cert:         filepath.Join(outDir, "server.crt"),
		Key:          filepath.Join(outDir, "server.key"),
		CA:           filepath.Join(outDir, "ca.crt"),
		Projects:     "~/.claude/projects",
		RegistryPath: "registry.json",
		AdaptersDir:  "adapters",
		ReposPath:    "repos",
		Verbose:      true,
	}
	cfgBytes, _ := yaml.Marshal(cfg)
	if err := os.WriteFile("config.yaml", cfgBytes, 0600); err != nil {
		return fmt.Errorf("write config.yaml: %w", err)
	}

	if err := os.MkdirAll(cfg.AdaptersDir, 0700); err != nil {
		return fmt.Errorf("create adapters dir: %w", err)
	}
	adapterPath := filepath.Join(cfg.AdaptersDir, "claude-code.json")
	if err := os.WriteFile(adapterPath, claudeAdapterJSON, 0600); err != nil {
		return fmt.Errorf("write claude adapter: %w", err)
	}

	fmt.Printf("wrote: %s/{ca.crt,ca.key,server.crt,server.key}  config.yaml  %s\n", outDir, adapterPath)
	return nil
}

func client(cmd *cobra.Command, args []string) error {
	name := args[0]
	clientsDir, _ := cmd.Flags().GetString("clients-dir")

	caDER, err := os.ReadFile(filepath.Join("server", "ca.crt"))
	if err != nil {
		return fmt.Errorf("read ca.crt: %w", err)
	}
	block, _ := pem.Decode(caDER)
	if block == nil {
		return fmt.Errorf("ca.crt: not PEM")
	}
	caCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse ca.crt: %w", err)
	}

	caKeyPEM, err := os.ReadFile(filepath.Join("server", "ca.key"))
	if err != nil {
		return fmt.Errorf("read ca.key: %w", err)
	}
	keyBlock, _ := pem.Decode(caKeyPEM)
	if keyBlock == nil {
		return fmt.Errorf("ca.key: not PEM")
	}
	caKey, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return fmt.Errorf("parse ca.key: %w", err)
	}

	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("gen client key: %w", err)
	}
	clientTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	clientDER, err := x509.CreateCertificate(rand.Reader, clientTemplate, caCert, &clientKey.PublicKey, caKey)
	if err != nil {
		return fmt.Errorf("create client cert: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: clientDER})
	keyDER, err := x509.MarshalECPrivateKey(clientKey)
	if err != nil {
		return fmt.Errorf("marshal client key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	outDir := filepath.Join(clientsDir, name)
	if err := os.MkdirAll(outDir, 0700); err != nil {
		return err
	}
	bundlePath := filepath.Join(outDir, name+".bundle")
	f, err := os.OpenFile(bundlePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("create bundle: %w", err)
	}
	defer f.Close()

	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{name + ".crt", certPEM},
		{name + ".key", keyPEM},
		{"ca.crt", caDER},
	} {
		if err := tw.WriteHeader(&tar.Header{
			Name: entry.name,
			Mode: 0600,
			Size: int64(len(entry.data)),
		}); err != nil {
			return err
		}
		if _, err := tw.Write(entry.data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gw.Close(); err != nil {
		return err
	}

	fmt.Printf("wrote: %s\n", bundlePath)
	return nil
}

func serve(cmd *cobra.Command, args []string) error {
	cfgPath := "config.yaml"
	if cmd.Flags().Lookup("config") != nil {
		cfgPath, _ = cmd.Flags().GetString("config")
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", cfgPath, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	if cfg.RegistryPath == "" {
		cfg.RegistryPath = "registry.json"
	}
	if cfg.AdaptersDir == "" {
		cfg.AdaptersDir = "adapters"
	}
	if cfg.ReposPath == "" {
		cfg.ReposPath = "repos"
	}

	if _, err := adapters.LoadDir(cfg.AdaptersDir); err != nil {
		return fmt.Errorf("load adapters: %w", err)
	}

	projectsDir := cfg.Projects
	if strings.HasPrefix(projectsDir, "~/") {
		home, _ := os.UserHomeDir()
		projectsDir = filepath.Join(home, projectsDir[2:])
	}

	store := fileStore{path: cfg.RegistryPath}
	factory := func(paneName, dir string) app.TmuxDriver {
		return tmuxbridge.New(paneName, dir)
	}
	sw := adapters.NewClaudeWatcher(projectsDir)
	a, err := app.New(store, gitops.New(), factory, sw, cfg.ReposPath)
	if err != nil {
		return fmt.Errorf("init app: %w", err)
	}
	if err := a.StartWorkspaceBridges(); err != nil {
		return fmt.Errorf("start bridges: %w", err)
	}
	defer a.StopWorkspaceBridges()

	ln, err := transport.Listen(cfg.Addr, cfg.Cert, cfg.Key, cfg.CA)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer ln.Close()
	fmt.Printf("listening on %s (press Enter to stop)\n", cfg.Addr)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		bufio.NewReader(os.Stdin).ReadString('\n')
		stop()
	}()

	serverexchange.Serve(ctx, ln, a, cfg.Verbose)
	return nil
}

func writePEM(path, pemType string, der []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return pem.Encode(f, &pem.Block{Type: pemType, Bytes: der})
}

func writeKeyPEM(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	return writePEM(path, "EC PRIVATE KEY", der)
}
