package app

import (
	"context"
	"testing"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/tenancy/internal/domain"
	"github.com/antonyrejith/portun/internal/platform/keystore"
)

// activeHostRepo resolves every host to one active tenant; the other methods
// of the port are never called by ResolveHost.
type activeHostRepo struct{ Repository }

func (activeHostRepo) ResolveHost(_ context.Context, host string) (domain.Host, domain.Tenant, error) {
	return domain.Host{Host: host}, domain.Tenant{Slug: "acme", Status: domain.TenantActive}, nil
}

// BenchmarkResolveHost measures the cached path of host resolution, the
// lookup every request of the Management API starts with.
func BenchmarkResolveHost(b *testing.B) {
	s, err := New(Deps{
		Repo: activeHostRepo{}, Auditor: &audit.Auditor{}, Keys: &keystore.Store{},
		BaseDomain: "portun.test", ExportDir: b.TempDir(),
	})
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	const host = "acme-production.portun.test"
	if _, _, err := s.ResolveHost(ctx, host); err != nil { // fills the cache
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := s.ResolveHost(ctx, host); err != nil {
			b.Fatal(err)
		}
	}
}
