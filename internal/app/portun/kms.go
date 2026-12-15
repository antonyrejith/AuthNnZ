package portun

import (
	"context"
	"log/slog"

	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/kms"
	"github.com/antonyrejith/portun/internal/platform/kms/local"
	"github.com/antonyrejith/portun/internal/platform/kms/openbao"
)

// CheckpointKeyName is the name of the KMS key that signs audit checkpoints.
const CheckpointKeyName = "audit-checkpoints"

// keyring is a KMS and the way to name its keys.
type keyring struct {
	kms kms.KMS
	// ref returns the reference of the key with the given name, as the
	// provider's CreateKey would have returned it.
	ref func(name string) kms.KeyRef
}

// newKeyring builds the KMS selected by cfg. For OpenBao it also checks the
// connection and the mount's configuration.
func newKeyring(ctx context.Context, cfg KMSConfig) (keyring, error) {
	switch cfg.Provider {
	case ProviderLocal:
		k, err := local.New(local.Config{File: cfg.LocalFile, MasterKey: cfg.LocalMasterKey})
		if err != nil {
			return keyring{}, err //nolint:wrapcheck // already an *errs.Error
		}
		return keyring{kms: k, ref: func(name string) kms.KeyRef { return kms.KeyRef(local.RefPrefix + name) }}, nil
	case ProviderOpenBao:
		k, err := openbao.New(openbao.Config{
			Address: cfg.OpenBaoAddr, Token: cfg.OpenBaoToken, Mount: cfg.OpenBaoMount,
			CACertFile: cfg.OpenBaoCACertFile, Timeout: cfg.OpenBaoTimeout, AllowInsecureHTTP: cfg.OpenBaoAllowInsecureHTTP,
		})
		if err != nil {
			return keyring{}, err //nolint:wrapcheck // already an *errs.Error
		}
		if err := k.Check(ctx); err != nil {
			return keyring{}, err //nolint:wrapcheck // already an *errs.Error
		}
		mount := cfg.OpenBaoMount
		return keyring{kms: k, ref: func(name string) kms.KeyRef { return kms.KeyRef(openbao.RefPrefix + mount + "/" + name) }}, nil
	default:
		return keyring{}, errs.New(errs.CodeInvalidRequest, "unknown KMS provider")
	}
}

// ensureCheckpointKey creates the checkpoint signing key when it does not
// exist and returns its reference. Providers refuse to create a name twice
// (errs.CodeConflict), which here means "it exists": the reference is then
// derived from the provider's reference format and checked by reading the
// key's public part, so a destroyed or wrongly typed key fails the start
// instead of the first checkpoint.
func (r keyring) ensureCheckpointKey(ctx context.Context, logger *slog.Logger) (kms.KeyRef, error) {
	ref, err := r.kms.CreateKey(ctx, CheckpointKeyName, kms.PurposeSign)
	switch {
	case err == nil:
		logger.InfoContext(ctx, "audit checkpoint signing key created", slog.String("key_ref", string(ref)))
		return ref, nil
	case !errs.Is(err, errs.CodeConflict):
		return "", errs.Wrap(errs.CodeOf(err), err, "create the audit checkpoint signing key")
	}
	ref = r.ref(CheckpointKeyName)
	if _, err := r.kms.PublicKey(ctx, ref); err != nil {
		return "", errs.Wrap(errs.CodeOf(err), err, "the audit checkpoint signing key exists but cannot be used")
	}
	logger.InfoContext(ctx, "audit checkpoint signing key found", slog.String("key_ref", string(ref)))
	return ref, nil
}
