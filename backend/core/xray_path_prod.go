//go:build production

package core

// allowDevXrayLookup is strictly false in production builds so untrusted CWD/PATH xray.exe
// binaries can NEVER hijack the bundled official sidecar.
const allowDevXrayLookup = false
