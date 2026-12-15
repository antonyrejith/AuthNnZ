package apimw

import (
	"context"
	"errors"
	"testing"

	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

func TestETagAndIfMatch(t *testing.T) {
	t.Parallel()
	for _, v := range []int64{1, 9, 1234567890123} {
		if got, err := ParseIfMatch(ETag(v)); err != nil || got != v {
			t.Errorf("ParseIfMatch(%s) = %d, %v", ETag(v), got, err)
		}
	}
	for _, in := range []string{``, `3`, `W/"3"`, `*`, `"0"`, `"-1"`, `"abc"`, `""`, `"1", "2"`, `"9223372036854775808"`} {
		if _, err := ParseIfMatch(in); !errs.Is(err, errs.CodePreconditionFailed) {
			t.Errorf("ParseIfMatch(%q) = %v", in, err)
		}
	}
}

func TestParseID(t *testing.T) {
	t.Parallel()
	id, err := ids.New[ids.TenantKind]()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ParseID[ids.TenantKind]("/p", id.String()); err != nil || got != id {
		t.Fatalf("ParseID = %v, %v", got, err)
	}
	_, err = ParseID[ids.TenantKind]("/p", "ten_uuuuuuuuuuuuuuuuuuuuuuuuuu")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code() != errs.CodeValidationFailed || e.Fields()[0].Pointer != "/p" {
		t.Fatalf("ParseID of a bad ID = %v", err)
	}
}

func TestChangeReasonOfContext(t *testing.T) {
	t.Parallel()
	if ChangeReason(context.Background()) != "" {
		t.Fatal("a reason without a scope")
	}
	ctx := scope.WithRequest(context.Background(), scope.Request{ChangeReason: "why"})
	if ChangeReason(ctx) != "why" {
		t.Fatal("reason lost")
	}
}

func TestRemapFields(t *testing.T) {
	t.Parallel()
	err := errs.New(errs.CodePermissionDenied, "m").WithFields(errs.FieldError{Pointer: "/a", Code: "c", Detail: "d"})
	out := RemapFields(err, func(p string) string { return "/x" + p })
	var e *errs.Error
	if !errors.As(out, &e) || e.Code() != errs.CodePermissionDenied || e.Message() != "m" || e.Fields()[0].Pointer != "/x/a" {
		t.Fatalf("RemapFields = %v", out)
	}
	plain := errs.New(errs.CodeNotFound, "n")
	if !errors.Is(RemapFields(plain, func(string) string { return "/y" }), plain) {
		t.Fatal("an error without fields changed")
	}
	other := errors.New("boom")
	if !errors.Is(RemapFields(other, nil), other) {
		t.Fatal("a foreign error changed")
	}
}
