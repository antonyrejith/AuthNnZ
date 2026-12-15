package portun

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/antonyrejith/portun/internal/platform/bus"
	"github.com/antonyrejith/portun/internal/platform/config"
	"github.com/antonyrejith/portun/internal/platform/db"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/httpx"
	plog "github.com/antonyrejith/portun/internal/platform/log"
	"github.com/antonyrejith/portun/internal/platform/outbox"
	"github.com/antonyrejith/portun/internal/platform/secret"
	"github.com/antonyrejith/portun/internal/platform/telemetry"
)

// EnvPrefix is the prefix of every environment variable of the process.
const EnvPrefix = "PORTUN_"

// KMS providers.
const (
	ProviderLocal   = "local"
	ProviderOpenBao = "openbao"
)

// minFingerprintRoot is the shortest accepted fingerprint root secret.
const minFingerprintRoot = 32

// instanceIDPattern is what the bus accepts in consumer names.
var instanceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ServeConfig is the configuration of "portun serve". See the package
// documentation for every variable.
type ServeConfig struct {
	LogLevel        string        `env:"LOG_LEVEL" default:"info"`
	InstanceID      string        `env:"INSTANCE_ID"`
	Region          string        `env:"REGION" default:"local"`
	Cell            string        `env:"CELL"`
	BaseDomain      string        `env:"BASE_DOMAIN" required:"true"`
	DataDir         string        `env:"DATA_DIR" default:"/var/lib/portun"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" default:"25s"`
	TrustedProxies  []string      `env:"TRUSTED_PROXIES"`

	HTTP       httpx.ServerConfig `envPrefix:"HTTP_"`
	DB         db.Config          `envPrefix:"DB_"`
	Bus        bus.Config         `envPrefix:"BUS_"`
	KMS        KMSConfig          `envPrefix:"KMS_"`
	API        APIConfig          `envPrefix:"API_"`
	Audit      AuditConfig        `envPrefix:"AUDIT_"`
	Outbox     outbox.RelayConfig `envPrefix:"OUTBOX_"`
	Reconciler ReconcilerConfig   `envPrefix:"RECONCILER_"`
	Telemetry  telemetry.Config   `envPrefix:"TELEMETRY_"`
}

// KMSConfig selects and configures the key management service.
type KMSConfig struct {
	// Provider is "local" (file-backed, development and single-node) or
	// "openbao" (transit engine).
	Provider string `env:"PROVIDER" default:"local"`
	// LocalFile is the local KMS key file (default DataDir/kms.json).
	LocalFile string `env:"LOCAL_FILE"`
	// LocalMasterKey seals the local KMS file: 32 bytes, standard base64.
	LocalMasterKey secret.String `env:"LOCAL_MASTER_KEY"`

	OpenBaoAddr              string        `env:"OPENBAO_ADDR"`
	OpenBaoToken             secret.String `env:"OPENBAO_TOKEN"`
	OpenBaoMount             string        `env:"OPENBAO_MOUNT" default:"transit"`
	OpenBaoCACertFile        string        `env:"OPENBAO_CA_CERT_FILE"`
	OpenBaoTimeout           time.Duration `env:"OPENBAO_TIMEOUT" default:"10s"`
	OpenBaoAllowInsecureHTTP bool          `env:"OPENBAO_ALLOW_INSECURE_HTTP"`
}

// APIConfig configures the HTTP APIs.
type APIConfig struct {
	// OperatorTokenSHA256 is the hex SHA-256 digest of the bootstrap operator
	// bearer token. The token itself never reaches the process.
	OperatorTokenSHA256 string `env:"OPERATOR_TOKEN_SHA256" required:"true"`
}

// AuditConfig configures audit integrity and background jobs.
type AuditConfig struct {
	// FingerprintRoot is the root of the secret-fingerprint keys: standard
	// base64 of at least 32 bytes.
	FingerprintRoot secret.String `env:"FINGERPRINT_ROOT" required:"true"`
	// TSAURL is the RFC 3161 timestamp authority.
	TSAURL string `env:"TSA_URL" required:"true"`
	// TSARootsFile holds PEM certificates that verify timestamp tokens.
	TSARootsFile       string        `env:"TSA_ROOTS_FILE"`
	CheckpointInterval time.Duration `env:"CHECKPOINT_INTERVAL" default:"1m"`
	RetentionInterval  time.Duration `env:"RETENTION_INTERVAL" default:"1h"`
	// SpoolDir is the audit spool (default DataDir/spool).
	SpoolDir      string `env:"SPOOL_DIR"`
	SpoolMaxBytes int64  `env:"SPOOL_MAX_BYTES"`
}

// ReconcilerConfig configures the change-capture reconciler, which runs only
// when ReplicationURL is set.
type ReconcilerConfig struct {
	ReplicationURL secret.String `env:"REPLICATION_URL"`
	Slot           string        `env:"SLOT" default:"portun_audit_reconciler"`
	Publication    string        `env:"PUBLICATION" default:"portun_audit"`
}

// MigrateConfig is the configuration of "portun migrate".
type MigrateConfig struct {
	LogLevel string `env:"LOG_LEVEL" default:"info"`
	// OwnerURL connects as the role that owns the schemas.
	OwnerURL secret.String `env:"DB_OWNER_URL" required:"true"`
	// AppPassword and PlatformPassword are the passwords --bootstrap-roles
	// gives portun_app and portun_platform.
	AppPassword      secret.String `env:"DB_APP_PASSWORD"`
	PlatformPassword secret.String `env:"DB_PLATFORM_PASSWORD"`
	// ReconcilerPublication is the publication --reconciler-publication
	// creates.
	ReconcilerPublication string `env:"RECONCILER_PUBLICATION" default:"portun_audit"`
}

// LoadServeConfig loads, completes and validates the configuration of
// "portun serve" from lookup.
func LoadServeConfig(lookup config.LookupFunc) (ServeConfig, error) {
	var cfg ServeConfig
	if err := config.Load(EnvPrefix, &cfg, lookup); err != nil {
		return ServeConfig{}, err //nolint:wrapcheck // already an *errs.Error
	}
	cfg.complete()
	if err := cfg.Validate(); err != nil {
		return ServeConfig{}, err
	}
	return cfg, nil
}

// LoadMigrateConfig loads the configuration of "portun migrate" from lookup.
func LoadMigrateConfig(lookup config.LookupFunc) (MigrateConfig, error) {
	var cfg MigrateConfig
	if err := config.Load(EnvPrefix, &cfg, lookup); err != nil {
		return MigrateConfig{}, err //nolint:wrapcheck // already an *errs.Error
	}
	return cfg, nil
}

// complete fills the settings whose defaults depend on other settings.
func (c *ServeConfig) complete() {
	c.DataDir = filepath.Clean(c.DataDir)
	if c.InstanceID == "" {
		c.InstanceID = defaultInstanceID()
	}
	if c.KMS.LocalFile == "" {
		c.KMS.LocalFile = filepath.Join(c.DataDir, "kms.json")
	}
	if c.Audit.SpoolDir == "" {
		c.Audit.SpoolDir = filepath.Join(c.DataDir, "spool")
	}
	if c.Bus.URL == "" && c.Bus.Embedded.StoreDir == "" {
		c.Bus.Embedded.StoreDir = filepath.Join(c.DataDir, "nats")
	}
	// The HTTP drain budget is the process's shutdown budget.
	c.HTTP.ShutdownTimeout = c.ShutdownTimeout
}

// defaultInstanceID is the host name made valid for a bus consumer name.
func defaultInstanceID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "portun"
	}
	id := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		}
		return '-'
	}, host)
	if len(id) > 64 {
		id = id[:64]
	}
	return id
}

// Validate reports every invalid setting at once. Values are never included
// in the messages.
func (c ServeConfig) Validate() error {
	var problems []string
	add := func(name, detail string) {
		problems = append(problems, EnvPrefix+strings.ToUpper(name)+" "+detail)
	}
	if _, err := plog.ParseLevel(c.LogLevel); err != nil {
		add("log_level", "must be debug, info, warn or error")
	}
	if !instanceIDPattern.MatchString(c.InstanceID) {
		add("instance_id", "must be 1 to 64 letters, digits, '_' or '-'")
	}
	if c.ShutdownTimeout <= 0 {
		add("shutdown_timeout", "must be positive")
	}
	if c.Audit.CheckpointInterval <= 0 {
		add("audit_checkpoint_interval", "must be positive")
	}
	if c.Audit.RetentionInterval <= 0 {
		add("audit_retention_interval", "must be positive")
	}
	if c.Audit.SpoolMaxBytes < 0 {
		add("audit_spool_max_bytes", "must not be negative")
	}
	if root, err := decodeFingerprintRoot(c.Audit.FingerprintRoot); err != nil || len(root) < minFingerprintRoot {
		add("audit_fingerprint_root", "must be standard base64 of at least 32 bytes")
	}
	if u, err := url.Parse(c.Audit.TSAURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		add("audit_tsa_url", "must be an http or https URL")
	}
	if d, err := hex.DecodeString(strings.TrimSpace(c.API.OperatorTokenSHA256)); err != nil || len(d) != sha256.Size {
		add("api_operator_token_sha256", "must be 64 hexadecimal characters (SHA-256)")
	}
	for _, f := range c.kmsProblems() {
		add(f.name, f.detail)
	}
	if err := c.DB.Validate(); err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	if len(problems) > 0 {
		return errs.New(errs.CodeInvalidRequest, "invalid configuration: "+strings.Join(problems, "; "))
	}
	return nil
}

type problem struct{ name, detail string }

func (c ServeConfig) kmsProblems() []problem {
	var out []problem
	switch c.KMS.Provider {
	case ProviderLocal:
		if c.KMS.LocalMasterKey.IsEmpty() {
			out = append(out, problem{"kms_local_master_key", "is required for the local KMS"})
		}
	case ProviderOpenBao:
		if c.KMS.OpenBaoAddr == "" {
			out = append(out, problem{"kms_openbao_addr", "is required for the OpenBao KMS"})
		}
		if c.KMS.OpenBaoToken.IsEmpty() {
			out = append(out, problem{"kms_openbao_token", "is required for the OpenBao KMS"})
		}
	default:
		out = append(out, problem{"kms_provider", "must be local or openbao"})
	}
	return out
}

// decodeFingerprintRoot decodes the base64 fingerprint root.
func decodeFingerprintRoot(s secret.String) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s.Reveal()))
	if err != nil {
		return nil, errs.New(errs.CodeInvalidRequest, "the fingerprint root is not base64")
	}
	return b, nil
}
