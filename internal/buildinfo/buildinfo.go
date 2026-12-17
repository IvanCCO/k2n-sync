// Package buildinfo holds values stamped into the binary at build time.
package buildinfo

// Version is the release version. Release builds set it with
// -ldflags "-X github.com/IvanCCO/k2n-sync/internal/buildinfo.Version=X.Y.Z".
var Version = "0.0.0"
