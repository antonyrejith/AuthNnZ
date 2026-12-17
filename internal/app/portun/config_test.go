package portun_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antonyrejith/portun/internal/app/portun"
)

const (
	testDBSecret    = "postgres://portun_app:app-secret-pw@db:5432/portun"
	testTokenSecret = "operator-token-value-0123456789"
)

// testMasterKey is a fixed 32-byte test key, base64.
var testMasterKey = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

// validEnv is a complete configuration for the local KMS.
func validEnv() map[string]string {
	root := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	sum := sha256.Sum256([]byte(testTokenSecret))
	return map[string]string{
		"PORTUN_BASE_DOMAIN":               "portun.test",
		"PORTUN_DATA_DIR":                  "/data",
		"PORTUN_DB_APP_URL":                testDBSecret,
		"PORTUN_DB_PLATFORM_URL":           "postgres://portun_platform:platform-secret-pw@db:5432/portun",
		"PORTUN_KMS_LOCAL_MASTER_KEY":      testMasterKey,
		"PORTUN_AUDIT_FINGERPRINT_ROOT":    root,
		"PORTUN_AUDIT_TSA_URL":             "http://tsa.example/tsr",
		"PORTUN_API_OPERATOR_TOKEN_SHA256": hex.EncodeToString(sum[:]),
	}
}

func lookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

// TestLoadServeConfigDefaults loads a minimal valid environment and checks
// the defaults and the settings derived from other settings.
//
// Covers: GOV-01
func TestLoadServeConfigDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := portun.LoadServeConfig(lookup(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"kms provider", cfg.KMS.Provider, portun.ProviderLocal},
		{"kms file", cfg.KMS.LocalFile, filepath.Join("/data", "kms.json")},
		{"spool dir", cfg.Audit.SpoolDir, filepath.Join("/data", "spool")},
		{"nats dir", cfg.Bus.Embedded.StoreDir, filepath.Join("/data", "nats")},
		{"shutdown timeout", cfg.ShutdownTimeout, 25 * time.Second},
		{"http shutdown timeout", cfg.HTTP.ShutdownTimeout, 25 * time.Second},
		{"http addr", cfg.HTTP.Addr, ":8080"},
		{"retention interval", cfg.Audit.RetentionInterval, time.Hour},
		{"checkpoint interval", cfg.Audit.CheckpointInterval, time.Minute},
		{"reconciler slot", cfg.Reconciler.Slot, "portun_audit_reconciler"},
		{"reconciler publication", cfg.Reconciler.Publication, "portun_audit"},
		{"reconciler disabled", cfg.Reconciler.ReplicationURL.IsEmpty(), true},
		{"region", cfg.Region, "local"},
		{"log level", cfg.LogLevel, "info"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if cfg.InstanceID == "" {
		t.Error("the instance ID has no default")
	}
}

// TestLoadServeConfigOverrides keeps explicit values over the derived ones.
//
// Covers: GOV-01
func TestLoadServeConfigOverrides(t *testing.T) {
	t.Parallel()
	env := validEnv()
	env["PORTUN_SHUTDOWN_TIMEOUT"] = "40s"
	env["PORTUN_INSTANCE_ID"] = "node-1"
	env["PORTUN_KMS_LOCAL_FILE"] = "/keys/kms.json"
	env["PORTUN_AUDIT_SPOOL_DIR"] = "/spool"
	env["PORTUN_BUS_URL"] = "tls://nats:4222"
	env["PORTUN_RECONCILER_REPLICATION_URL"] = "postgres://repl@db/portun"
	cfg, err := portun.LoadServeConfig(lookup(env))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ShutdownTimeout != 40*time.Second || cfg.HTTP.ShutdownTimeout != 40*time.Second || cfg.InstanceID != "node-1" ||
		cfg.KMS.LocalFile != "/keys/kms.json" || cfg.Audit.SpoolDir != "/spool" || cfg.Bus.Embedded.StoreDir != "" || cfg.Reconciler.ReplicationURL.IsEmpty() {
		t.Fatalf("overrides not kept: %+v", cfg)
	}
}

// TestLoadServeConfigInvalid checks that every problem is reported at once,
// by variable name, and that no secret value appears in the message.
//
// Covers: GOV-01
func TestLoadServeConfigInvalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(map[string]string)
		want   []string
	}{
		{"nothing set", func(env map[string]string) { clear(env) }, []string{
			"PORTUN_BASE_DOMAIN", "PORTUN_DB_APP_URL", "PORTUN_DB_PLATFORM_URL", "PORTUN_AUDIT_FINGERPRINT_ROOT",
			"PORTUN_AUDIT_TSA_URL", "PORTUN_API_OPERATOR_TOKEN_SHA256",
		}},
		{"bad provider", func(env map[string]string) { env["PORTUN_KMS_PROVIDER"] = "vault" }, []string{"PORTUN_KMS_PROVIDER"}},
		{"local without master key", func(env map[string]string) { delete(env, "PORTUN_KMS_LOCAL_MASTER_KEY") }, []string{"PORTUN_KMS_LOCAL_MASTER_KEY"}},
		{"openbao without address and token", func(env map[string]string) {
			env["PORTUN_KMS_PROVIDER"] = "openbao"
		}, []string{"PORTUN_KMS_OPENBAO_ADDR", "PORTUN_KMS_OPENBAO_TOKEN"}},
		{"short fingerprint root", func(env map[string]string) {
			env["PORTUN_AUDIT_FINGERPRINT_ROOT"] = base64.StdEncoding.EncodeToString([]byte("too short"))
		}, []string{"PORTUN_AUDIT_FINGERPRINT_ROOT"}},
		{"fingerprint root not base64", func(env map[string]string) { env["PORTUN_AUDIT_FINGERPRINT_ROOT"] = "%%%" }, []string{"PORTUN_AUDIT_FINGERPRINT_ROOT"}},
		{"bad TSA URL", func(env map[string]string) { env["PORTUN_AUDIT_TSA_URL"] = "ftp://tsa" }, []string{"PORTUN_AUDIT_TSA_URL"}},
		{"bad token digest", func(env map[string]string) { env["PORTUN_API_OPERATOR_TOKEN_SHA256"] = "abc" }, []string{"PORTUN_API_OPERATOR_TOKEN_SHA256"}},
		{"bad log level", func(env map[string]string) { env["PORTUN_LOG_LEVEL"] = "loud" }, []string{"PORTUN_LOG_LEVEL"}},
		{"bad instance ID", func(env map[string]string) { env["PORTUN_INSTANCE_ID"] = "has space" }, []string{"PORTUN_INSTANCE_ID"}},
		{"bad duration", func(env map[string]string) { env["PORTUN_SHUTDOWN_TIMEOUT"] = "soon" }, []string{"PORTUN_SHUTDOWN_TIMEOUT"}},
		{"negative shutdown timeout", func(env map[string]string) { env["PORTUN_SHUTDOWN_TIMEOUT"] = "-1s" }, []string{"PORTUN_SHUTDOWN_TIMEOUT"}},
		{"zero checkpoint interval", func(env map[string]string) { env["PORTUN_AUDIT_CHECKPOINT_INTERVAL"] = "-1m" }, []string{"PORTUN_AUDIT_CHECKPOINT_INTERVAL"}},
		{"negative retention interval", func(env map[string]string) { env["PORTUN_AUDIT_RETENTION_INTERVAL"] = "-1h" }, []string{"PORTUN_AUDIT_RETENTION_INTERVAL"}},
		{"negative spool size", func(env map[string]string) { env["PORTUN_AUDIT_SPOOL_MAX_BYTES"] = "-1" }, []string{"PORTUN_AUDIT_SPOOL_MAX_BYTES"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := validEnv()
			tt.mutate(env)
			_, err := portun.LoadServeConfig(lookup(env))
			if err == nil {
				t.Fatal("no error")
			}
			msg := err.Error()
			for _, w := range tt.want {
				if !strings.Contains(msg, w) {
					t.Errorf("error does not mention %q: %v", w, err)
				}
			}
			for _, secretValue := range []string{testDBSecret, testMasterKey, "platform-secret-pw"} {
				if strings.Contains(msg, secretValue) {
					t.Errorf("error leaks a secret value: %v", err)
				}
			}
		})
	}
}

// TestLoadMigrateConfig loads the migrate configuration.
//
// Covers: GOV-01
func TestLoadMigrateConfig(t *testing.T) {
	t.Parallel()
	if _, err := portun.LoadMigrateConfig(lookup(nil)); err == nil || !strings.Contains(err.Error(), "PORTUN_DB_OWNER_URL") {
		t.Fatalf("missing owner URL: %v", err)
	}
	cfg, err := portun.LoadMigrateConfig(lookup(map[string]string{"PORTUN_DB_OWNER_URL": "postgres://owner@db/portun"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OwnerURL.IsEmpty() || cfg.ReconcilerPublication != "portun_audit" || cfg.LogLevel != "info" {
		t.Fatalf("config = %+v", cfg)
	}
}
