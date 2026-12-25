//go:build !production

package core

// allowDevXrayLookup permits locating repo-local build/windows/xray/<arch>/xray.exe during go test / wails dev.
const allowDevXrayLookup = true
