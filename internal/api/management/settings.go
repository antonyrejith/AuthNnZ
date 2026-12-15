package management

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/go-faster/jx"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/mgmtgen"
	"github.com/antonyrejith/portun/internal/modules/config"
	"github.com/antonyrejith/portun/internal/platform/errs"
)

func (h *handler) GetEffectiveSettings(ctx context.Context, params mgmtgen.GetEffectiveSettingsParams) (mgmtgen.GetEffectiveSettingsRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	items, err := h.config.EffectiveSettingsAt(ctx, config.LevelEnvironment, params.Keys)
	if err != nil {
		return nil, queryKeys(err)
	}
	return effectiveList(items), nil
}

func (h *handler) GetTenantSettings(ctx context.Context, params mgmtgen.GetTenantSettingsParams) (mgmtgen.GetTenantSettingsRes, error) {
	ctx, err := tenantOnly(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.config.EffectiveSettingsAt(ctx, config.LevelTenant, params.Keys)
	if err != nil {
		return nil, queryKeys(err)
	}
	return effectiveList(items), nil
}

func (h *handler) UpdateEnvironmentSettings(ctx context.Context, req mgmtgen.SettingsPatch, params mgmtgen.UpdateEnvironmentSettingsParams) (mgmtgen.UpdateEnvironmentSettingsRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	return h.patchSettings(ctx, config.LevelEnvironment, req)
}

func (h *handler) UpdateTenantSettings(ctx context.Context, req mgmtgen.SettingsPatch, _ mgmtgen.UpdateTenantSettingsParams) (mgmtgen.UpdateTenantSettingsRes, error) {
	ctx, err := tenantOnly(ctx)
	if err != nil {
		return nil, err
	}
	return h.patchSettings(ctx, config.LevelTenant, req)
}

// patchSettings saves every change of the patch in one audited transaction
// (config.Module.SetSettings: all or none; a failure reports every problem)
// and returns the changed settings as they are now in force. The keys are
// processed in sorted order, so the status of a failure (that of the first
// failing key) does not depend on map order.
func (h *handler) patchSettings(ctx context.Context, level config.Level, patch mgmtgen.SettingsPatch) (*mgmtgen.EffectiveSettingList, error) {
	keys := make([]string, 0, len(patch))
	for k := range patch {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	changes := make([]config.SettingChange, 0, len(keys))
	for _, k := range keys {
		c := patch[k]
		expected := int64(-1) // skip the check
		if v, ok := c.ExpectedVersion.Get(); ok {
			expected = v
		}
		changes = append(changes, config.SettingChange{Key: k, Mode: config.Mode(c.Mode), Value: json.RawMessage(c.Value), ExpectedVersion: expected})
	}
	if _, err := h.config.SetSettings(ctx, level, changes); err != nil {
		return nil, apimw.RemapFields(err, func(pointer string) string { return keyPointer(keys, pointer) }) //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	items, err := h.config.EffectiveSettingsAt(ctx, level, keys)
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	return effectiveList(items), nil
}

// keyPointer rewrites a pointer of config.Module.SetSettings, "/<index>" or
// "/<index>/<field>", to "/<key>" or "/<key>/<field>", where key is the
// setting key at that index of keys.
func keyPointer(keys []string, pointer string) string {
	rest := strings.TrimPrefix(pointer, "/")
	index, tail, _ := strings.Cut(rest, "/")
	i, err := strconv.Atoi(index)
	if err != nil || i < 0 || i >= len(keys) {
		return pointer
	}
	out := "/" + escapePointer(keys[i])
	if tail != "" {
		out += "/" + tail
	}
	return out
}

// queryKeys points a field error about the keys parameter at the query.
func queryKeys(err error) error {
	return apimw.RemapFields(err, func(pointer string) string { //nolint:wrapcheck // *errs.Error rendered by the error handler
		if pointer == "/keys" || strings.HasPrefix(pointer, "/keys/") {
			return "/query" + pointer
		}
		return pointer
	})
}

func (h *handler) ResetSettings(ctx context.Context, req *mgmtgen.ResetSettingsRequest, params mgmtgen.ResetSettingsParams) (mgmtgen.ResetSettingsRes, error) {
	ctx, err := h.environmentScope(ctx, params.EnvironmentID)
	if err != nil {
		return nil, err
	}
	dryRun := req.DryRun.Or(false)
	// The specification marks the header optional because a dry run needs no
	// reason; applying the reset does.
	if !dryRun && apimw.ChangeReason(ctx) == "" {
		return nil, errs.New(errs.CodeValidationFailed, "The request contains invalid headers.").WithFields(errs.FieldError{
			Pointer: "/headers/" + apimw.HeaderChangeReason, Code: "required",
			Detail: "this operation requires a " + apimw.HeaderChangeReason + " header unless dry_run is true",
		})
	}
	items, err := h.config.ResetSettings(ctx, config.LevelEnvironment, req.Scope, dryRun)
	if err != nil {
		return nil, apimw.RemapFields(err, func(pointer string) string { //nolint:wrapcheck // *errs.Error rendered by the error handler
			if pointer == "/patterns" || strings.HasPrefix(pointer, "/patterns/") {
				return "/scope" + strings.TrimPrefix(pointer, "/patterns")
			}
			return pointer
		})
	}
	list := effectiveList(items)
	return &mgmtgen.ResetSettingsResult{DryRun: dryRun, Items: list.Items}, nil
}

func effectiveList(in []config.EffectiveSetting) *mgmtgen.EffectiveSettingList {
	items := make([]mgmtgen.EffectiveSetting, 0, len(in))
	for _, e := range in {
		out := mgmtgen.EffectiveSetting{
			Key: mgmtgen.SettingKey(e.Key), Mode: mgmtgen.SettingMode(e.Mode), OwnValue: jx.Raw(e.OwnValue), Value: jx.Raw(e.Value),
			Source: mgmtgen.SettingLevel(e.Source), Policy: mgmtgen.SettingPolicy(e.Policy),
		}
		if v, ok := e.Versions[config.LevelPlatform]; ok {
			out.Versions.Platform = mgmtgen.NewOptInt64(v)
		}
		if v, ok := e.Versions[config.LevelTenant]; ok {
			out.Versions.Tenant = mgmtgen.NewOptInt64(v)
		}
		if v, ok := e.Versions[config.LevelEnvironment]; ok {
			out.Versions.Environment = mgmtgen.NewOptInt64(v)
		}
		items = append(items, out)
	}
	return &mgmtgen.EffectiveSettingList{Items: items}
}
