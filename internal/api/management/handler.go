package management

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/go-faster/jx"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/mgmtgen"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/modules/tenancy"
	"github.com/antonyrejith/portun/internal/platform/db/page"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/scope"
	"github.com/antonyrejith/portun/internal/platform/secret"
)

// security accepts the request when the authentication middleware has set an
// actor. Credentials are checked there, before the request body is read; this
// guards against a server that was built without that middleware.
type security struct{}

// HandleOperatorToken implements mgmtgen.SecurityHandler.
func (security) HandleOperatorToken(ctx context.Context, _ mgmtgen.OperationName, _ mgmtgen.OperatorToken) (context.Context, error) {
	if _, ok := scope.ActorFrom(ctx); !ok {
		return ctx, errs.New(errs.CodeUnauthenticated, "A valid bearer token is required.")
	}
	return ctx, nil
}

// handler implements mgmtgen.Handler with the tenancy, config and audit
// facades.
type handler struct {
	tenancy     *tenancy.Module
	config      *config.Module
	audit       *audit.Search
	platformURL secret.String
	verify      audit.VerifyOptions
}

var _ mgmtgen.Handler = (*handler)(nil)

// errEnvironmentNotFound is the answer for an environment that does not exist
// and for one that belongs to another tenant: the two must not differ.
func errEnvironmentNotFound() error {
	return errs.New(errs.CodeNotFound, "The environment does not exist.")
}

// environmentScope returns ctx with the scope's environment set to the
// environment named in the path. The tenant is the one the host resolved to
// (set by the tenancy middleware); the environment must be one of its own.
func (h *handler) environmentScope(ctx context.Context, raw mgmtgen.EnvironmentId) (context.Context, error) {
	t, err := scope.TenantFrom(ctx)
	if err != nil {
		return ctx, err //nolint:wrapcheck // already an *errs.Error
	}
	env, err := apimw.ParseID[ids.EnvironmentKind]("/path/environment_id", string(raw))
	if err != nil {
		return ctx, err
	}
	envs, err := h.tenancy.ListEnvironments(ctx, t.TenantID)
	if err != nil {
		return ctx, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	for _, e := range envs {
		if e.ID == env {
			return scope.WithTenant(ctx, scope.Tenant{TenantID: t.TenantID, EnvironmentID: env}), nil
		}
	}
	return ctx, errEnvironmentNotFound()
}

// tenantScope returns ctx with the scope reduced to the tenant: operations
// at the tenant level do not belong to the environment of the host.
func tenantOnly(ctx context.Context) (context.Context, error) {
	t, err := scope.TenantFrom(ctx)
	if err != nil {
		return ctx, err //nolint:wrapcheck // already an *errs.Error
	}
	return scope.WithTenant(ctx, scope.Tenant{TenantID: t.TenantID}), nil
}

// ---- configuration objects

func (h *handler) CreateConfigDraft(ctx context.Context, req *mgmtgen.CreateConfigDraftRequest, params mgmtgen.CreateConfigDraftParams) (mgmtgen.CreateConfigDraftRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	spec, err := specJSON(req.Spec)
	if err != nil {
		return nil, err
	}
	obj, ver, err := h.config.CreateDraft(ctx, req.Kind, req.Name, spec, req.Note.Or(""))
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	v, err := versionOut(ver)
	if err != nil {
		return nil, err
	}
	return &mgmtgen.ConfigDraftHeaders{
		ETag:     apimw.ETag(obj.Version),
		Location: Prefix + "environments/" + string(params.EnvironmentID) + "/config/objects/" + obj.ID.String(),
		Response: mgmtgen.ConfigDraft{Object: objectOut(obj), Version: v},
	}, nil
}

func (h *handler) UpdateConfigDraft(ctx context.Context, req *mgmtgen.UpdateConfigDraftRequest, params mgmtgen.UpdateConfigDraftParams) (mgmtgen.UpdateConfigDraftRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.ConfigObjectKind]("/path/object_id", string(params.ObjectID))
	if err != nil {
		return nil, err
	}
	expected, err := apimw.ParseIfMatch(params.IfMatch)
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}
	spec, err := specJSON(req.Spec)
	if err != nil {
		return nil, err
	}
	ver, err := h.config.UpdateDraft(ctx, id, expected, spec, req.Note.Or(""))
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	v, err := versionOut(ver)
	if err != nil {
		return nil, err
	}
	// The module advances the object's version by exactly one per update, under
	// the lock that checked expected.
	return &mgmtgen.ConfigVersionHeaders{ETag: apimw.ETag(expected + 1), Response: v}, nil
}

func (h *handler) GetConfigObject(ctx context.Context, params mgmtgen.GetConfigObjectParams) (mgmtgen.GetConfigObjectRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.ConfigObjectKind]("/path/object_id", string(params.ObjectID))
	if err != nil {
		return nil, err
	}
	obj, err := h.config.GetObject(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	return &mgmtgen.ConfigObjectHeaders{ETag: apimw.ETag(obj.Version), Response: objectOut(obj)}, nil
}

func (h *handler) ValidateConfigObject(ctx context.Context, params mgmtgen.ValidateConfigObjectParams) (mgmtgen.ValidateConfigObjectRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.ConfigObjectKind]("/path/object_id", string(params.ObjectID))
	if err != nil {
		return nil, err
	}
	rep, err := h.config.Validate(ctx, id, params.Version)
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	out := &mgmtgen.ValidationReport{
		ObjectID: mgmtgen.ConfigObjectId(rep.ObjectID.String()), Version: rep.Version, Valid: rep.Valid,
		Issues: make([]mgmtgen.ValidationIssue, 0, len(rep.Issues)),
	}
	for _, i := range rep.Issues {
		out.Issues = append(out.Issues, mgmtgen.ValidationIssue{Pointer: i.Pointer, Code: i.Code, Message: i.Message})
	}
	return out, nil
}

func (h *handler) ListConfigVersions(ctx context.Context, params mgmtgen.ListConfigVersionsParams) (mgmtgen.ListConfigVersionsRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.ConfigObjectKind]("/path/object_id", string(params.ObjectID))
	if err != nil {
		return nil, err
	}
	rows, next, err := h.config.ListVersions(ctx, id, page.Request{Size: params.PageSize.Or(0), Token: params.PageToken.Or("")})
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	items := make([]mgmtgen.ConfigVersion, 0, len(rows))
	for _, v := range rows {
		out, err := versionOut(v)
		if err != nil {
			return nil, err
		}
		items = append(items, out)
	}
	return &mgmtgen.ConfigVersionList{Items: items, NextPageToken: next}, nil
}

func (h *handler) DiffConfigVersions(ctx context.Context, params mgmtgen.DiffConfigVersionsParams) (mgmtgen.DiffConfigVersionsRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.ConfigObjectKind]("/path/object_id", string(params.ObjectID))
	if err != nil {
		return nil, err
	}
	entries, err := h.config.Diff(ctx, id, params.From, params.To)
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	items := make([]mgmtgen.DiffEntry, 0, len(entries))
	for _, e := range entries {
		item := mgmtgen.DiffEntry{Op: mgmtgen.DiffEntryOp(e.Op), Path: e.Path}
		if item.Before, err = rawValue(e.Before); err != nil {
			return nil, err
		}
		if item.After, err = rawValue(e.After); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return &mgmtgen.ConfigDiff{ObjectID: params.ObjectID, From: params.From, To: params.To, Items: items}, nil
}

func (h *handler) PublishConfig(ctx context.Context, req *mgmtgen.PublishRequest, params mgmtgen.PublishConfigParams) (mgmtgen.PublishConfigRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	objects := make([]ids.ConfigObjectID, 0, len(req.ObjectIds))
	for i, raw := range req.ObjectIds {
		id, err := apimw.ParseID[ids.ConfigObjectKind]("/object_ids/"+strconv.Itoa(i), string(raw))
		if err != nil {
			return nil, err
		}
		objects = append(objects, id)
	}
	pub, err := h.config.Publish(ctx, objects, req.Note.Or(""))
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	out := publicationOut(pub)
	return &out, nil
}

func (h *handler) RollbackConfigObject(ctx context.Context, req *mgmtgen.RollbackRequest, params mgmtgen.RollbackConfigObjectParams) (mgmtgen.RollbackConfigObjectRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.ConfigObjectKind]("/path/object_id", string(params.ObjectID))
	if err != nil {
		return nil, err
	}
	pub, err := h.config.Rollback(ctx, id, req.ToVersion, req.Note.Or(""))
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	out := publicationOut(pub)
	return &out, nil
}

// ---- conversions

// specJSON returns the JSON document of a spec.
func specJSON(spec mgmtgen.ConfigSpec) (json.RawMessage, error) {
	m := make(map[string]json.RawMessage, len(spec))
	for k, v := range spec {
		m[k] = json.RawMessage(v)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, errs.New(errs.CodeValidationFailed, "The request contains invalid fields.").
			WithFields(errs.FieldError{Pointer: "/spec", Code: "invalid", Detail: "the spec is not valid JSON"})
	}
	return raw, nil
}

// specOut returns the spec of a stored version. A spec that is not a JSON
// object cannot be written through this API; one that exists would be a
// defect of the store, not of the client.
func specOut(raw json.RawMessage) (mgmtgen.ConfigSpec, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, err, "management api: a stored spec is not a JSON object")
	}
	out := make(mgmtgen.ConfigSpec, len(m))
	for k, v := range m {
		out[k] = jx.Raw(v)
	}
	return out, nil
}

// rawValue returns v as raw JSON; nil is "no value" (an empty Raw, which the
// generated encoder omits).
func rawValue(v any) (jx.Raw, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, err, "management api: encode a value")
	}
	return jx.Raw(raw), nil
}

func objectOut(o config.Object) mgmtgen.ConfigObject {
	return mgmtgen.ConfigObject{
		ID: mgmtgen.ConfigObjectId(o.ID.String()), EnvironmentID: mgmtgen.EnvironmentId(o.EnvironmentID.String()),
		Kind: o.Kind, Name: o.Name, Status: mgmtgen.ConfigObjectStatus(o.Status), CurrentVersion: o.CurrentVersion,
		Version: o.Version, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
	}
}

func versionOut(v config.Version) (mgmtgen.ConfigVersion, error) {
	spec, err := specOut(v.Spec)
	if err != nil {
		return mgmtgen.ConfigVersion{}, err
	}
	out := mgmtgen.ConfigVersion{
		ObjectID: mgmtgen.ConfigObjectId(v.ObjectID.String()), Version: v.Version, Status: mgmtgen.ConfigVersionStatus(v.Status),
		Spec: spec, Checksum: v.Checksum, ChangeNote: v.ChangeNote, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt,
	}
	if v.PublishedAt != nil {
		out.PublishedAt = mgmtgen.NewOptDateTime(*v.PublishedAt)
	}
	return out, nil
}

func publicationOut(p config.Publication) mgmtgen.Publication {
	out := mgmtgen.Publication{
		EnvironmentID: mgmtgen.EnvironmentId(p.EnvironmentID.String()), BundleVersion: p.BundleVersion, Checksum: p.Checksum,
		PublishedAt: p.PublishedAt, PublishedBy: p.PublishedBy, ChangeNote: p.ChangeNote,
		Objects: make([]mgmtgen.PublishedObject, 0, len(p.Objects)),
	}
	for _, o := range p.Objects {
		out.Objects = append(out.Objects, mgmtgen.PublishedObject{ObjectID: mgmtgen.ConfigObjectId(o.ObjectID.String()), Version: o.Version})
	}
	return out
}

// escapePointer escapes a JSON Pointer token (RFC 6901).
func escapePointer(s string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(s)
}
