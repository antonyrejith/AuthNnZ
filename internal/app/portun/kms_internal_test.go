package portun

import (
	"encoding/base64"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/kms"
	"github.com/antonyrejith/portun/internal/platform/kms/local"
	"github.com/antonyrejith/portun/internal/platform/secret"
)

// masterKey is a fixed 32-byte test key, base64.
var masterKey = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// TestEnsureCheckpointKey creates the signing key, finds it again on the
// next start (the same reference) and refuses an unusable one.
//
// Covers: GOV-01
func TestEnsureCheckpointKey(t *testing.T) {
	t.Parallel()
	ring, err := newKeyring(t.Context(), KMSConfig{
		Provider: ProviderLocal, LocalFile: filepath.Join(t.TempDir(), "kms.json"), LocalMasterKey: secret.NewString(masterKey),
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := ring.ensureCheckpointKey(t.Context(), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if first != kms.KeyRef(local.RefPrefix+CheckpointKeyName) {
		t.Fatalf("ref = %q", first)
	}
	second, err := ring.ensureCheckpointKey(t.Context(), discardLogger())
	if err != nil || second != first {
		t.Fatalf("second start: %q, %v", second, err)
	}
	// The key signs.
	sig, err := ring.kms.Sign(t.Context(), second, []byte("head"))
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ring.kms.PublicKey(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}
	if err := kms.Verify(pub, []byte("head"), sig.DER); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
	// A destroyed key keeps its name: starting fails instead of the first
	// checkpoint.
	if err := ring.kms.DestroyKey(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if _, err := ring.ensureCheckpointKey(t.Context(), discardLogger()); err == nil {
		t.Fatal("a destroyed checkpoint key was accepted")
	}
}

// TestEnsureCheckpointKeyFileKMSPersists reopens the local KMS file and finds
// the key created by the first process.
//
// Covers: GOV-01
func TestEnsureCheckpointKeyFileKMSPersists(t *testing.T) {
	t.Parallel()
	cfg := KMSConfig{Provider: ProviderLocal, LocalFile: filepath.Join(t.TempDir(), "kms.json"), LocalMasterKey: secret.NewString(masterKey)}
	var refs [2]kms.KeyRef
	for i := range refs {
		ring, err := newKeyring(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if refs[i], err = ring.ensureCheckpointKey(t.Context(), discardLogger()); err != nil {
			t.Fatal(err)
		}
	}
	if refs[0] != refs[1] {
		t.Fatalf("refs = %v", refs)
	}
}

// TestNewKeyringErrors covers the provider and configuration failures.
//
// Covers: GOV-01
func TestNewKeyringErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cfg  KMSConfig
	}{
		{"unknown provider", KMSConfig{Provider: "vault"}},
		{"local with a short master key", KMSConfig{Provider: ProviderLocal, LocalFile: filepath.Join(t.TempDir(), "k.json"), LocalMasterKey: secret.NewString("c2hvcnQ=")}},
		{"openbao with a plain http address", KMSConfig{
			Provider: ProviderOpenBao, OpenBaoAddr: "http://127.0.0.1:1", OpenBaoToken: secret.NewString("t"), OpenBaoMount: "transit", OpenBaoTimeout: 1,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := newKeyring(t.Context(), tt.cfg); err == nil {
				t.Fatal("no error")
			}
		})
	}
}

// TestRegisterEvents registers every module's events once and refuses a
// second registration on the same registry.
//
// Covers: GOV-01
func TestRegisterEvents(t *testing.T) {
	t.Parallel()
	r := auditRegistry(t)
	for _, name := range []string{TypePlatformKEKCreated, "tenant.created", "config.draft_saved"} {
		if _, ok := r.Lookup(name); !ok {
			t.Errorf("event type %q is not registered", name)
		}
	}
	if err := registerEvents(r); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("second registration = %v", err)
	}
}

func auditRegistry(t *testing.T) *audit.Registry {
	t.Helper()
	r := audit.NewRegistry()
	if err := registerEvents(r); err != nil {
		t.Fatal(err)
	}
	return r
}
