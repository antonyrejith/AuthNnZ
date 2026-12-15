package portun

import (
	"crypto/x509"
	"os"
	"path/filepath"

	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/platform/errs"
)

// tsaRoots are the trust anchors of timestamp tokens.
type tsaRoots struct {
	// pool verifies tokens when they are received; nil means they are
	// stored unverified (an operator verifies later with portunctl).
	pool *x509.CertPool
	// verify is the trust configuration of the Management API's integrity
	// verification.
	verify audit.VerifyOptions
}

// loadTSARoots reads the PEM file at path; an empty path means no roots.
func loadTSARoots(path string) (tsaRoots, error) {
	if path == "" {
		return tsaRoots{}, nil
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return tsaRoots{}, errs.Wrap(errs.CodeInvalidRequest, err, "read the timestamp authority roots file")
	}
	pool, err := audit.ParseTSARoots(data)
	if err != nil {
		return tsaRoots{}, err //nolint:wrapcheck // already an *errs.Error
	}
	return tsaRoots{pool: pool, verify: audit.VerifyOptions{TSARoots: pool}}, nil
}
