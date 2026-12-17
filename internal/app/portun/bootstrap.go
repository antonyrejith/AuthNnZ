package portun

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/platform/db"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

// Bootstrap constants.
const (
	// TypePlatformKEKCreated is the audit event of the platform's
	// key-encryption key being created.
	TypePlatformKEKCreated = "platform_kek.created"
	// BootstrapActorID is the actor of the bootstrap changes.
	BootstrapActorID = "portun-bootstrap"

	ocsfEntityManagement = 3004
)

// registerEvents registers the event types of every module and of the
// bootstrap on r (the built-in types are already there).
func registerEvents(r *audit.Registry) error {
	if err := tenancy.RegisterEvents(r); err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	if err := config.RegisterEvents(r); err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	return r.Register(audit.EventType{Name: TypePlatformKEKCreated, Category: audit.CategoryKeyManagement, OCSFClassUID: ocsfEntityManagement}) //nolint:wrapcheck // already an *errs.Error
}

// ensurePlatformKEK creates the platform's key-encryption key (the one of the
// zero tenant, which protects the personal data of platform audit records)
// when keys.tenant_keks has none. The creation is one audited platform
// change. It is idempotent and safe when several instances start at once: a
// concurrent creation makes this insert fail with a conflict, which means the
// key exists (the KMS key made by the losing instance stays unused, as the
// key store documents). A destroyed platform key is an error.
func ensurePlatformKEK(ctx context.Context, d *db.DB, a *audit.Auditor, keys *keystore.Store, logger *slog.Logger) error {
	state, err := platformKEKState(ctx, d)
	if err != nil {
		return err
	}
	if state == kekActive {
		logger.InfoContext(ctx, "platform key-encryption key found")
		return nil
	}
	if state == kekDestroyed {
		return errs.New(errs.CodeInternal, "the platform key-encryption key was destroyed; the platform audit chain cannot be protected")
	}
	ctx = scope.WithActor(ctx, scope.Actor{Type: scope.ActorSystem, ID: BootstrapActorID})
	err = a.PlatformChange(ctx, func(ctx context.Context, tx *audit.Tx) error {
		_, rows, err := keys.CreateTenantKEK(ctx, tx, ids.TenantID{})
		if err != nil {
			return err //nolint:wrapcheck // already an *errs.Error
		}
		refs := make([]audit.RowRef, 0, len(rows))
		for _, r := range rows {
			refs = append(refs, audit.RowRef{Table: r.Table, Key: r.Key})
		}
		return tx.Record(audit.Record{
			Type: TypePlatformKEKCreated, Target: &audit.Target{Type: "kek", ID: "platform"}, Rows: refs,
		})
	})
	switch {
	case err == nil:
		logger.InfoContext(ctx, "platform key-encryption key created")
		return nil
	case errs.Is(err, errs.CodeConflict):
		logger.InfoContext(ctx, "platform key-encryption key created by another instance")
		return nil
	default:
		return errs.Wrap(errs.CodeOf(err), err, "create the platform key-encryption key")
	}
}

type kekState int

const (
	kekMissing kekState = iota
	kekActive
	kekDestroyed
)

func platformKEKState(ctx context.Context, d *db.DB) (kekState, error) {
	state := kekMissing
	err := d.ReadPlatform(ctx, func(ctx context.Context, q db.Querier) error {
		var destroyed bool
		err := q.QueryRow(ctx, `SELECT destroyed_at IS NOT NULL FROM keys.tenant_keks WHERE tenant_id = $1`, ids.TenantID{}.UUID()).Scan(&destroyed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err //nolint:wrapcheck // mapped by ReadPlatform
		case destroyed:
			state = kekDestroyed
		default:
			state = kekActive
		}
		return nil
	})
	if err != nil {
		return kekMissing, errs.Wrap(errs.CodeOf(err), err, "read the platform key-encryption key")
	}
	return state, nil
}
