# Changelog

All notable changes to mcpgen will be documented in this file.

## Unreleased

## [0.1.0] - 2026-12-30

First tagged release. The changes below are relative to the untagged
versions that were available before.

### Added

- The whole specification is checked before any file is written: unknown
  keys, duplicate names, names that generate conflicting Go code, and
  everything that would make the server panic at startup
- Names with characters that Go does not allow, such as `text/plain` or
  `2fa.enable`, generate valid identifiers
- `x-mcp-file` arguments
- The `models` section works in JSON configurations
- `mcpgen version` reports the version of binaries built with `go install`

### Changed

- **Breaking**: unknown keys in the configuration and in the specification
  are errors. They used to be ignored
- **Breaking**: every validation keyword of a schema is published and
  enforced, including those next to a `$ref`. Many used to be dropped, so
  servers may reject calls that they accepted before
- **Breaking**: `go.probo.inc/mcpgen/type` works on inline properties and array
  items, so their Go types change. It used to be ignored there, and is an
  error where it cannot be used
- **Breaking**: the constant for an empty enum value ends with `Empty`
- The `destructive` and `openWorld` hints are only sent when they are set.
  Clients assume that they are true otherwise
- `$dynamicRef` is an error. It used to be dropped

### Fixed

- A panic in a resource or prompt handler no longer crashes the server
- A `RecoverFunc` that returns nil no longer turns a panic into a success
- Regenerating no longer deletes comments, helper methods, or code that
  follows the orphaned handlers
- A decimal `multipleOf`, such as `0.01`, accepts valid values
- Titles, descriptions and names are escaped in the generated code
- Recursive schemas, nullable types and enum names
