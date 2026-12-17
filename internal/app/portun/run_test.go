package portun_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/antonyrejith/portun/internal/app/portun"
	"github.com/antonyrejith/portun/internal/platform/version"
)

// TestRunDispatch checks the subcommand dispatch, the exit statuses and that
// startup problems are named without leaking secret values.
//
// Covers: GOV-01
func TestRunDispatch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no command", wantCode: portun.ExitUsage, wantStderr: "usage: portun"},
		{name: "unknown command", args: []string{"frobnicate"}, wantCode: portun.ExitUsage, wantStderr: `unknown command "frobnicate"`},
		{name: "help", args: []string{"help"}, wantCode: portun.ExitOK, wantStdout: "usage: portun"},
		{name: "version", args: []string{"version"}, wantCode: portun.ExitOK, wantStdout: `"go_version"`},
		{name: "version with an argument", args: []string{"version", "x"}, wantCode: portun.ExitUsage},
		{name: "version with an unknown flag", args: []string{"version", "--nope"}, wantCode: portun.ExitUsage, wantStderr: "flag provided but not defined"},
		{name: "serve without configuration", args: []string{"serve"}, wantCode: portun.ExitFailure, wantStderr: "PORTUN_BASE_DOMAIN is required"},
		{name: "serve with an argument", args: []string{"serve", "now"}, wantCode: portun.ExitUsage},
		{
			name: "serve with a bad provider", args: []string{"serve"}, env: withEnv("PORTUN_KMS_PROVIDER", "vault"),
			wantCode: portun.ExitFailure, wantStderr: "PORTUN_KMS_PROVIDER",
		},
		{name: "migrate without an owner URL", args: []string{"migrate"}, wantCode: portun.ExitFailure, wantStderr: "PORTUN_DB_OWNER_URL is required"},
		{name: "migrate with an unknown flag", args: []string{"migrate", "--drop-everything"}, wantCode: portun.ExitUsage, wantStderr: "flag provided but not defined"},
		{name: "migrate with an argument", args: []string{"migrate", "up"}, wantCode: portun.ExitUsage},
		{
			name: "migrate bootstrap without passwords", args: []string{"migrate", "--bootstrap-roles"},
			env:      map[string]string{"PORTUN_DB_OWNER_URL": "postgres://owner:owner-secret-pw@127.0.0.1:1/portun"},
			wantCode: portun.ExitFailure, wantStderr: "PORTUN_DB_APP_PASSWORD",
		},
		{
			name: "migrate with a bad log level", args: []string{"migrate"},
			env:      map[string]string{"PORTUN_DB_OWNER_URL": "postgres://owner@127.0.0.1:1/portun", "PORTUN_LOG_LEVEL": "loud"},
			wantCode: portun.ExitFailure, wantStderr: "unknown log level",
		},
		{
			name: "migrate with an unreachable database", args: []string{"migrate"},
			env:      map[string]string{"PORTUN_DB_OWNER_URL": "postgres://owner:owner-secret-pw@127.0.0.1:1/portun?connect_timeout=1"},
			wantCode: portun.ExitFailure, wantStderr: "portun: migrate:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := portun.Run(t.Context(), tt.args, lookup(tt.env), &stdout, &stderr)
			if code != tt.wantCode {
				t.Fatalf("exit = %d, want %d\nstdout: %s\nstderr: %s", code, tt.wantCode, &stdout, &stderr)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want %q", &stdout, tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want %q", &stderr, tt.wantStderr)
			}
			for _, leaked := range []string{testDBSecret, "owner-secret-pw", "app-secret-pw"} {
				if strings.Contains(stdout.String()+stderr.String(), leaked) {
					t.Errorf("output leaks a secret value: %s%s", &stdout, &stderr)
				}
			}
		})
	}
}

// TestVersionOutput checks that the version command prints the build
// information as JSON.
//
// Covers: GOV-01
func TestVersionOutput(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := portun.Run(t.Context(), []string{"version"}, lookup(nil), &stdout, &stderr); code != portun.ExitOK {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	var got version.Info
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v: %s", err, &stdout)
	}
	if got != version.Get() {
		t.Fatalf("version = %+v, want %+v", got, version.Get())
	}
}

// withEnv is a valid configuration with one variable changed.
func withEnv(key, value string) map[string]string {
	env := validEnv()
	env[key] = value
	return env
}
