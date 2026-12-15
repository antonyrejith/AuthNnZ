package openapi_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/ogen-go/ogen"
)

// parameterPatterns returns, for every parameter of every operation of a
// specification, the schema.pattern it requires ("" for none), keyed by
// "METHOD path in name". References to components are resolved.
func parameterPatterns(t *testing.T, spec []byte) map[string]string {
	t.Helper()
	doc, err := ogen.Parse(spec)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	pattern := func(s *ogen.Schema) string {
		for range 10 { // follow a chain of $ref
			if s == nil {
				return ""
			}
			if s.Ref == "" {
				return s.Pattern
			}
			s = doc.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
		}
		return ""
	}
	out := map[string]string{}
	add := func(method, path string, ps []*ogen.Parameter) {
		for _, p := range ps {
			if p.Ref != "" {
				p = doc.Components.Parameters[strings.TrimPrefix(p.Ref, "#/components/parameters/")]
			}
			if p == nil {
				continue
			}
			out[method+" "+path+" "+p.In+" "+p.Name] = pattern(p.Schema)
		}
	}
	for path, item := range doc.Paths {
		ops := map[string]*ogen.Operation{
			"GET": item.Get, "PUT": item.Put, "POST": item.Post, "DELETE": item.Delete, "OPTIONS": item.Options,
			"HEAD": item.Head, "PATCH": item.Patch, "TRACE": item.Trace,
		}
		for method, op := range ops {
			if op == nil {
				continue
			}
			add(method, path, item.Parameters)
			add(method, path, op.Parameters)
		}
	}
	return out
}

// changedPatterns lists the parameters of the baseline whose pattern differs
// in current. oasdiff does not report a changed pattern of a parameter, but
// a client that validates by the published pattern breaks on it (ADR-0018).
func changedPatterns(t *testing.T, baseline, current []byte) []string {
	t.Helper()
	base, cur := parameterPatterns(t, baseline), parameterPatterns(t, current)
	var out []string
	for key, want := range base {
		got, ok := cur[key]
		if ok && got != want {
			out = append(out, key+": "+want+" -> "+got)
		}
	}
	sort.Strings(out)
	return out
}

// TestPublishedParameterPatternsUnchanged: every path, query and header
// parameter of an operation that is in a baseline keeps its schema.pattern.
// A modified copy of a specification fails the check.
//
// Covers: GOV-11
func TestPublishedParameterPatternsUnchanged(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"platform", "management"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			baseline, err := os.ReadFile(filepath.Join("baseline", name+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			current, err := os.ReadFile(filepath.Join(name, "openapi.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if got := changedPatterns(t, baseline, current); len(got) != 0 {
				t.Fatalf("parameter patterns changed since the baseline:\n%s", strings.Join(got, "\n"))
			}
			base := parameterPatterns(t, baseline)
			withPattern := 0
			for _, p := range base {
				if p != "" {
					withPattern++
				}
			}
			if withPattern == 0 {
				t.Fatal("the baseline has no parameter with a pattern: the check would prove nothing")
			}

			// A copy with one pattern changed (an identifier of 27 characters
			// instead of 26) is caught, and so is one with a pattern removed.
			text := string(current)
			for _, mod := range []struct{ name, old, new string }{
				{"changed", "{26}$'", "{27}$'"},
				{"removed", "      pattern: '^", "      x-was-pattern: '^"},
			} {
				if !strings.Contains(text, mod.old) {
					t.Fatalf("the specification has no %q to modify", mod.old)
				}
				modified := strings.ReplaceAll(text, mod.old, mod.new)
				if got := changedPatterns(t, baseline, []byte(modified)); len(got) == 0 {
					t.Errorf("a %s pattern was not detected", mod.name)
				}
			}
		})
	}
}
