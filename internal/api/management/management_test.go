package management

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-faster/jx"

	"github.com/antonyrejith/portun/api/openapi"
	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/mgmtgen"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/idempotency"
	"github.com/antonyrejith/portun/internal/platform/secret"
)

// TestNewRequiresDependencies: a missing dependency or a bad token digest
// stops the server from starting.
func TestNewRequiresDependencies(t *testing.T) {
	t.Parallel()
	full := Deps{
		Tenancy: new(tenancy.Module), Config: new(config.Module), Audit: new(audit.Search),
		PlatformDatabaseURL: secret.NewString("postgres://x"), Idempotency: new(idempotency.Store),
	}
	if _, err := New(full); err != nil {
		t.Fatalf("New with every dependency: %v", err)
	}
	for name, mutate := range map[string]func(*Deps){
		"no tenancy":     func(d *Deps) { d.Tenancy = nil },
		"no config":      func(d *Deps) { d.Config = nil },
		"no audit":       func(d *Deps) { d.Audit = nil },
		"no database":    func(d *Deps) { d.PlatformDatabaseURL = secret.String{} },
		"no idempotency": func(d *Deps) { d.Idempotency = nil },
		"bad digest":     func(d *Deps) { d.Auth = apimw.AuthConfig{OperatorTokenSHA256: "zz"} },
	} {
		d := full
		mutate(&d)
		if _, err := New(d); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
}

// TestOperationTable: every operation names a management permission and an
// audit event, and the operations that change state say how.
func TestOperationTable(t *testing.T) {
	t.Parallel()
	ops, err := apimw.ParseOperations(openapi.Management)
	if err != nil {
		t.Fatal(err)
	}
	all := ops.All()
	if len(all) != 17 {
		t.Fatalf("%d operations, want 17", len(all))
	}
	for _, op := range all {
		if !strings.HasPrefix(op.Permission, "management.") {
			t.Errorf("%s: permission %q", op.OperationID, op.Permission)
		}
		read := strings.HasSuffix(op.Permission, ".read")
		if read && op.Method != http.MethodGet && op.OperationID != "validateConfigObject" {
			t.Errorf("%s: a read permission on %s", op.OperationID, op.Method)
		}
	}
	for id, reason := range map[string]bool{"publishConfig": true, "rollbackConfigObject": true, "createConfigDraft": false, "resetSettings": false} {
		info, _ := ops.Info(id)
		if info.ReasonRequired != reason {
			t.Errorf("%s: ReasonRequired = %v", id, info.ReasonRequired)
		}
	}
}

func TestKeyPointer(t *testing.T) {
	t.Parallel()
	keys := []string{"a.b", "c/d"}
	for in, want := range map[string]string{
		"/0": "/a.b", "/0/value": "/a.b/value", "/1/mode": "/c~1d/mode", "/2/value": "/2/value", "/x": "/x", "/": "/",
	} {
		if got := keyPointer(keys, in); got != want {
			t.Errorf("keyPointer(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQueryKeys(t *testing.T) {
	t.Parallel()
	err := errs.New(errs.CodeValidationFailed, "x").WithFields(
		errs.FieldError{Pointer: "/keys/1", Code: "unknown", Detail: "d"}, errs.FieldError{Pointer: "/other", Code: "c", Detail: "d"})
	var e *errs.Error
	if !errors.As(queryKeys(err), &e) {
		t.Fatal("the error lost its type")
	}
	fields := e.Fields()
	if fields[0].Pointer != "/query/keys/1" || fields[1].Pointer != "/other" {
		t.Fatalf("fields = %+v", fields)
	}
	plain := errors.New("boom")
	if !errors.Is(queryKeys(plain), plain) {
		t.Fatal("an error without fields changed")
	}
}

func TestSpecRoundTrip(t *testing.T) {
	t.Parallel()
	raw, err := specJSON(mgmtgen.ConfigSpec{"a": jx.Raw(`1`), "b": jx.Raw(`{"c":[true]}`)})
	if err != nil || string(raw) != `{"a":1,"b":{"c":[true]}}` {
		t.Fatalf("specJSON = %s, %v", raw, err)
	}
	if _, err := specJSON(mgmtgen.ConfigSpec{"a": jx.Raw(`{`)}); !errs.Is(err, errs.CodeValidationFailed) {
		t.Fatalf("invalid raw value: %v", err)
	}
	out, err := specOut(raw)
	if err != nil || len(out) != 2 || string(out["a"]) != "1" {
		t.Fatalf("specOut = %v, %v", out, err)
	}
	if _, err := specOut([]byte(`[1]`)); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("a spec that is not an object: %v", err)
	}
	if v, err := rawValue(nil); v != nil || err != nil {
		t.Fatalf("rawValue(nil) = %s, %v", v, err)
	}
	if v, err := rawValue(map[string]any{"x": 1}); err != nil || string(v) != `{"x":1}` {
		t.Fatalf("rawValue = %s, %v", v, err)
	}
	if _, err := rawValue(make(chan int)); err == nil {
		t.Fatal("rawValue of a channel succeeded")
	}
	if _, err := recordOut(audit.SearchRecord{Event: []byte(`[]`)}); err == nil {
		t.Fatal("recordOut of a non-object succeeded")
	}
}

func TestVerificationOut(t *testing.T) {
	t.Parallel()
	rep := &audit.VerifyReport{Chain: "ten_x", FromSeq: 1, ToSeq: 9, Events: 9, Failures: []audit.VerifyFailure{
		{Kind: "hash_mismatch", Sequence: 4, Detail: "d"}, {Kind: "checkpoint_linkage", CheckpointID: "chk_1", Detail: "e"},
	}}
	out := verificationOut(rep)
	if out.Ok || len(out.Failures) != 2 || out.Failures[0].Kind != "hash_mismatch" || out.Failures[0].Sequence.Or(0) != 4 ||
		out.Failures[1].Sequence.IsSet() || out.Failures[1].CheckpointID.Or("") != "chk_1" || out.ToSequence != 9 {
		t.Fatalf("verificationOut = %+v", out)
	}
	if clean := verificationOut(&audit.VerifyReport{}); !clean.Ok || clean.Failures == nil {
		t.Fatalf("clean report = %+v", clean)
	}
}

func TestCheckSequences(t *testing.T) {
	t.Parallel()
	if checkSequences(0, 5) != nil || checkSequences(5, 0) != nil || checkSequences(2, 2) != nil {
		t.Fatal("a valid range was rejected")
	}
	if !errs.Is(checkSequences(3, 2), errs.CodeValidationFailed) {
		t.Fatal("an inverted range was accepted")
	}
}

func TestStream(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	s, err := startStream(ctx, func(w io.Writer) error { _, err := io.WriteString(w, "line\n"); return err })
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(s); err != nil || string(b) != "line\n" {
		t.Fatalf("stream = %q, %v", b, err)
	}
	_ = s.Close()

	s, err = startStream(ctx, func(io.Writer) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(s); err != nil || len(b) != 0 {
		t.Fatalf("empty stream = %q, %v", b, err)
	}

	// A failure before any data is an error, not a stream.
	if _, err := startStream(ctx, func(io.Writer) error { return errs.New(errs.CodeUnavailable, "no") }); !errs.Is(err, errs.CodeUnavailable) {
		t.Fatalf("early failure: %v", err)
	}

	// A failure after the first bytes aborts the connection.
	s, err = startStream(ctx, func(w io.Writer) error {
		_, _ = io.WriteString(w, "x")
		return errors.New("late")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if r := recover(); r != any(http.ErrAbortHandler) {
			t.Fatalf("recovered %v, want http.ErrAbortHandler", r)
		}
	}()
	_, _ = io.ReadAll(s)
}
