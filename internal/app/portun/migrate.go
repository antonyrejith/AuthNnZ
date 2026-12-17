package portun

import (
	"context"
	"log/slog"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/platform/db/migrate"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/idempotency"
	"github.com/antonyrejith/portun/internal/platform/keystore"
	"github.com/antonyrejith/portun/internal/platform/outbox"
)

// MigrateOptions selects the optional steps of Migrate.
type MigrateOptions struct {
	// BootstrapRoles creates or resets portun_app and portun_platform
	// (migrate.EnsureRoles) before migrating. Development only: production
	// roles are provisioned by the deployment.
	BootstrapRoles bool
	// ReconcilerPublication creates or updates the logical-replication
	// publication the audit reconciler follows, after migrating.
	ReconcilerPublication bool
}

// MigrationSets returns every migration set in the order they are applied.
// No schema references another, so the order only has to be stable; it
// follows the dependency of purpose: delivery (outbox) and keys first, the
// audit store they feed, then the business modules and the API cache.
func MigrationSets() []migrate.Set {
	return []migrate.Set{
		outbox.Migrations(),
		keystore.Migrations(),
		audit.StoreMigrations(),
		tenancy.Migrations(),
		config.Migrations(),
		idempotency.Migrations(),
	}
}

// PublicationSchemas are the schemas the reconciler follows (the audit
// schema is always excluded by the reconciler itself).
func PublicationSchemas() []string {
	return []string{outbox.Schema, keystore.Schema, tenancy.Schema, "config"}
}

// Migrate applies every migration set as the owner role.
func Migrate(ctx context.Context, cfg MigrateConfig, opts MigrateOptions, logger *slog.Logger) error {
	if opts.BootstrapRoles {
		if cfg.AppPassword.IsEmpty() || cfg.PlatformPassword.IsEmpty() {
			return errs.New(errs.CodeInvalidRequest,
				"--bootstrap-roles needs PORTUN_DB_APP_PASSWORD and PORTUN_DB_PLATFORM_PASSWORD")
		}
		if err := migrate.EnsureRoles(ctx, cfg.OwnerURL, cfg.AppPassword, cfg.PlatformPassword); err != nil {
			return err //nolint:wrapcheck // already an *errs.Error
		}
		logger.InfoContext(ctx, "database roles ensured")
	}
	if err := migrate.Up(ctx, logger, cfg.OwnerURL, MigrationSets()...); err != nil {
		return err //nolint:wrapcheck // already an *errs.Error
	}
	logger.InfoContext(ctx, "migrations applied")
	if opts.ReconcilerPublication {
		if err := audit.EnsureReconcilerPublication(ctx, cfg.OwnerURL, cfg.ReconcilerPublication, PublicationSchemas()); err != nil {
			return err //nolint:wrapcheck // already an *errs.Error
		}
		logger.InfoContext(ctx, "reconciler publication ensured", slog.String("publication", cfg.ReconcilerPublication))
	}
	return nil
}
