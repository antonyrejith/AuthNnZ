//go:build integration

package portun_test

import (
	"crypto/x509"
	"os"
	"testing"

	"github.com/antonyrejith/portun/internal/modules/audit"
)

func mustRoots(t *testing.T, path string) *x509.CertPool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := audit.ParseTSARoots(data)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}
