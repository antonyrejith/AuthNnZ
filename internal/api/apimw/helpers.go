package apimw

import (
	"context"
	"errors"
	"strconv"

	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

// ETag is the strong validator of a version: the quoted decimal, such as
// "3". It is the only form of ETag the APIs issue.
func ETag(version int64) string { return `"` + strconv.FormatInt(version, 10) + `"` }

// ParseIfMatch returns the version named by an If-Match header: one strong
// validator, a quoted decimal such as "3". Weak validators, lists and "*" are
// rejected, as is every other form: the only ETags the APIs issue are quoted
// versions. Every failure is errs.CodePreconditionFailed (the APIs have no
// 428 error code, so a missing If-Match fails the same way).
func ParseIfMatch(v string) (int64, error) {
	bad := errs.New(errs.CodePreconditionFailed, `If-Match must be the current ETag of the resource, a quoted version such as "3".`)
	if len(v) < 3 || v[0] != '"' || v[len(v)-1] != '"' {
		return 0, bad
	}
	digits := v[1 : len(v)-1]
	for i := range len(digits) {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, bad
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 1 {
		return 0, bad
	}
	return n, nil
}

// ParseID parses a TypeID that already matched the specification's pattern
// (which cannot check that the suffix decodes). A failure is a validation
// error at pointer.
func ParseID[K ids.Kind](pointer, s string) (ids.ID[K], error) {
	id, err := ids.Parse[K](s)
	if err != nil {
		return id, errs.New(errs.CodeValidationFailed, "The request contains invalid fields.").
			WithFields(errs.FieldError{Pointer: pointer, Code: "invalid_format", Detail: "not a valid identifier"})
	}
	return id, nil
}

// ChangeReason returns the Change-Reason that Middleware recorded in the
// request scope (trimmed and checked), or "" when none was sent.
func ChangeReason(ctx context.Context) string {
	req, _ := scope.RequestFrom(ctx)
	return req.ChangeReason
}

// RemapFields returns err with the JSON Pointers of its field errors
// rewritten by fn, for a module that reports its inputs under its own names
// ("/patterns") where the API names them differently ("/scope"). An error
// without field errors is returned unchanged.
func RemapFields(err error, fn func(pointer string) string) error {
	var e *errs.Error
	if !errors.As(err, &e) {
		return err
	}
	fields := e.Fields()
	if len(fields) == 0 {
		return err
	}
	out := make([]errs.FieldError, len(fields))
	for i, f := range fields {
		out[i] = errs.FieldError{Pointer: fn(f.Pointer), Code: f.Code, Detail: f.Detail}
	}
	return errs.New(e.Code(), e.Message()).WithFields(out...)
}
