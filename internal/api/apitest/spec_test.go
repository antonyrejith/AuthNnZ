package apitest

import (
	"slices"
	"testing"
)

func TestOperations(t *testing.T) {
	t.Parallel()
	ops, err := Operations()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	count := map[string]int{}
	for _, op := range ops {
		if seen[op.OperationID] {
			t.Errorf("operationId %q is used by both specifications", op.OperationID)
		}
		seen[op.OperationID] = true
		count[op.API]++
		if op.Permission == "" || op.AuditEvent == "" || op.Method == "" || op.PathTemplate == "" {
			t.Errorf("incomplete operation %+v", op)
		}
	}
	if count[Platform] == 0 || count[Management] == 0 {
		t.Fatalf("operations per API = %v", count)
	}
}

func TestPathParamsAndMatch(t *testing.T) {
	t.Parallel()
	if got := PathParams("/v1/environments/{environment_id}/config/objects/{object_id}:rollback"); !slices.Equal(got, []string{"environment_id", "object_id"}) {
		t.Fatalf("PathParams = %v", got)
	}
	if got := PathParams("/v1/settings"); len(got) != 0 {
		t.Fatalf("PathParams = %v", got)
	}
	tests := []struct {
		template, path string
		want           bool
	}{
		{"/v1/settings", "/v1/settings", true},
		{"/v1/settings", "/v1/settings?keys=a", true},
		{"/v1/settings", "/v1/settings/x", false},
		{"/platform/v1/tenants/{tenant_id}", "/platform/v1/tenants/ten_1", true},
		{"/platform/v1/tenants/{tenant_id}", "/platform/v1/tenants/ten_1:suspend", false},
		{"/platform/v1/tenants/{tenant_id}:suspend", "/platform/v1/tenants/ten_1:suspend", true},
		{"/platform/v1/tenants/{tenant_id}:suspend", "/platform/v1/tenants/ten_1/hosts", false},
		{"/platform/v1/hosts/{host}", "/platform/v1/hosts/app.example.com", true},
		{"/platform/v1/hosts/{host}", "/platform/v1/hosts/", false},
		{"/v1/audit:export", "/v1/audit:export", true},
		{"/v1/audit:export", "/v1/audit:verify", false},
	}
	for _, tt := range tests {
		if got := MatchPath(tt.template, tt.path); got != tt.want {
			t.Errorf("MatchPath(%q, %q) = %v, want %v", tt.template, tt.path, got, tt.want)
		}
	}
}
