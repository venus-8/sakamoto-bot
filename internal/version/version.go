// Package version holds release identity injected at link time (default dev).
package version

import "runtime"

// Build identifies the running binary (tag or dev).
var Build = "dev"

// Commit is the short git sha the binary was built from (unknown outside CI/Docker).
var Commit = "unknown"

// Ref is the git tag or branch name the binary was built from (unknown outside CI/Docker).
var Ref = "unknown"

// BuiltAt is the build time, RFC3339 UTC (unknown outside CI/Docker).
var BuiltAt = "unknown"

// GoVersion is the toolchain that compiled the binary. It comes from the runtime,
// not a build argument, so it cannot disagree with the compiler.
func GoVersion() string { return runtime.Version() }
