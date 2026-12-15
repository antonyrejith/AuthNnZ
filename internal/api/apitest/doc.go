// Package apitest holds the test harnesses of the HTTP APIs that are
// generated from their OpenAPI documents (ADR-0017, "Matrices generated from
// the OpenAPI documents"): the permission matrix (SEC-09), the
// tenant-isolation matrix (TEN-03) and the audit-coverage matrix (GOV-11,
// GOV-01, GOV-16).
//
// The operations come from the specifications embedded in package openapi, so
// every current and future operation is checked without a hand-maintained
// list. What a test cannot derive from the document is a valid request for an
// operation: the fixture registry (integration build) supplies it, keyed by
// operationId, and the matrix tests fail when an operation has no fixture, so
// that a new operation cannot be added and forgotten.
//
// This file and spec.go are compiled without build tags; the fixtures, the
// harness and the matrix tests need PostgreSQL and carry the "integration"
// tag.
package apitest
