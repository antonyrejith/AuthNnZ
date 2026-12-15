package apimw

import (
	"errors"
	"strconv"
	"testing"

	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
)

// FuzzParseIfMatch: ParseIfMatch never panics, fails only with
// precondition_failed, accepts only quoted decimals and reads back every
// ETag the APIs issue.
func FuzzParseIfMatch(f *testing.F) {
	for _, s := range []string{`"1"`, `"3"`, `"9223372036854775807"`, `"0"`, `W/"3"`, `*`, ``, `"`, `""`, `"1", "2"`, `"007"`, "\"1\x00\"", `"٣"`} {
		f.Add(s, int64(1))
	}
	f.Fuzz(func(t *testing.T, v string, version int64) {
		n, err := ParseIfMatch(v)
		if err != nil {
			if !errs.Is(err, errs.CodePreconditionFailed) {
				t.Fatalf("ParseIfMatch(%q) failed with code %q", v, errs.CodeOf(err))
			}
		} else {
			if n < 1 || len(v) < 3 || v[0] != '"' || v[len(v)-1] != '"' {
				t.Fatalf("ParseIfMatch(%q) = %d, nil", v, n)
			}
			if _, perr := strconv.ParseInt(v[1:len(v)-1], 10, 64); perr != nil {
				t.Fatalf("ParseIfMatch(%q) accepted a non-number", v)
			}
		}
		// Round trip: every version the APIs can issue is read back.
		if version >= 1 {
			if got, err := ParseIfMatch(ETag(version)); err != nil || got != version {
				t.Fatalf("ParseIfMatch(ETag(%d)) = %d, %v", version, got, err)
			}
		}
	})
}

// FuzzParseID: ParseID never panics, fails only with validation_failed at
// the given pointer, and an ID it accepts prints back as the input.
func FuzzParseID(f *testing.F) {
	for _, s := range []string{"ten_01h455vb4pex5vsknk084sn02q", "ten_7zzzzzzzzzzzzzzzzzzzzzzzzz", "ten_", "", "env_01h455vb4pex5vsknk084sn02q", "ten_uuuuuuuuuuuuuuuuuuuuuuuuuu", "TEN_01H455VB4PEX5VSKNK084SN02Q"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		// A freshly issued ID always round-trips.
		fresh, err := ids.New[ids.TenantKind]()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := ParseID[ids.TenantKind]("/p", fresh.String()); err != nil || got != fresh {
			t.Fatalf("ParseID(%q) = %v, %v", fresh.String(), got, err)
		}
		id, err := ParseID[ids.TenantKind]("/path/tenant_id", s)
		if err != nil {
			if !errs.Is(err, errs.CodeValidationFailed) {
				t.Fatalf("ParseID(%q) failed with code %q", s, errs.CodeOf(err))
			}
			var e *errs.Error
			if !errors.As(err, &e) || len(e.Fields()) != 1 || e.Fields()[0].Pointer != "/path/tenant_id" {
				t.Fatalf("ParseID(%q) error has no field error at the pointer: %v", s, err)
			}
			return
		}
		if id.String() != s {
			t.Fatalf("ParseID(%q).String() = %q", s, id.String())
		}
	})
}
