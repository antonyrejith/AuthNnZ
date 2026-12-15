package app

import (
	"encoding/json"
	"testing"

	"github.com/antonyrejith/portun/internal/platform/ids"
)

// BenchmarkBundleEval measures one CEL evaluation from a compiled bundle:
// the cost a request pays to evaluate a published condition.
func BenchmarkBundleEval(b *testing.B) {
	r := NewRegistry()
	if err := r.RegisterKind(flowKind()); err != nil {
		b.Fatal(err)
	}
	tenant, err := ids.New[ids.TenantKind]()
	if err != nil {
		b.Fatal(err)
	}
	env, err := ids.New[ids.EnvironmentKind]()
	if err != nil {
		b.Fatal(err)
	}
	spec := json.RawMessage(`{"when":"x > 1 && x < 100","tags":"[x]","who":"{}","n":"x * 2","ratio":"1.5"}`)
	raw, sum, err := encodePayload(tenant, env, 1, nil, map[string]map[string]json.RawMessage{"flow": {"one": spec}})
	if err != nil {
		b.Fatal(err)
	}
	bundle, err := r.buildBundle(raw, sum)
	if err != nil {
		b.Fatal(err)
	}
	vars := map[string]any{"x": int64(4)}
	b.ReportAllocs()
	for b.Loop() {
		got, err := bundle.Eval("flow", "one", "/when", vars)
		if err != nil || got != true {
			b.Fatalf("Eval = %v, %v", got, err)
		}
	}
}
