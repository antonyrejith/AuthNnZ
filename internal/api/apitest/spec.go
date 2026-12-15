package apitest

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/antonyrejith/portun/api/openapi"
	"github.com/antonyrejith/portun/internal/api/apimw"
)

// Names of the specifications.
const (
	Platform   = "platform"
	Management = "management"
)

// Operation is one operation of a specification.
type Operation struct {
	apimw.OperationInfo
	// API is Platform or Management.
	API string
}

// Operations returns every operation of both embedded specifications,
// ordered by API and operationId.
func Operations() ([]Operation, error) {
	var out []Operation
	for _, s := range []struct {
		api  string
		spec []byte
	}{{Platform, openapi.Platform}, {Management, openapi.Management}} {
		table, err := apimw.ParseOperations(s.spec)
		if err != nil {
			return nil, fmt.Errorf("apitest: the %s specification: %w", s.api, err)
		}
		for _, info := range table.All() {
			out = append(out, Operation{OperationInfo: info, API: s.api})
		}
	}
	return out, nil
}

var paramPattern = regexp.MustCompile(`\{([^{}]+)\}`)

// PathParams returns the names of the parameters of a path template, in
// order.
func PathParams(template string) []string {
	var names []string
	for _, m := range paramPattern.FindAllStringSubmatch(template, -1) {
		names = append(names, m[1])
	}
	return names
}

// MatchPath reports whether path (without its query) is an instance of the
// path template: literal parts equal, each parameter one non-empty segment
// part (custom methods such as ":suspend" stay literal).
func MatchPath(template, path string) bool {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	var re strings.Builder
	re.WriteString("^")
	last := 0
	for _, loc := range paramPattern.FindAllStringIndex(template, -1) {
		re.WriteString(regexp.QuoteMeta(template[last:loc[0]]))
		re.WriteString(`[^/:?#]+`)
		last = loc[1]
	}
	re.WriteString(regexp.QuoteMeta(template[last:]))
	re.WriteString("$")
	return regexp.MustCompile(re.String()).MatchString(path)
}
