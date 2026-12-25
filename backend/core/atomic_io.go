package core

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// WriteFileAtomic writes data to a unique temporary file in the target directory,
// flushes it to disk via fsync, and atomically replaces path via os.Rename.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if path == "" {
		return errors.New("atomic write: empty path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".valtis-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, perm)
	var renameErr error
	for attempt := 0; attempt < 4; attempt++ {
		if renameErr = os.Rename(tmpPath, path); renameErr == nil {
			cleanup = false
			return nil
		}
		if runtime.GOOS != "windows" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	return renameErr
}

const (
	peMachineI386  uint16 = 0x014c
	peMachineAMD64 uint16 = 0x8664
	peMachineARM64 uint16 = 0xaa64
)

func expectedPEMachineForGOARCH(goarch string) (uint16, bool) {
	switch goarch {
	case "amd64":
		return peMachineAMD64, true
	case "arm64":
		return peMachineARM64, true
	case "386":
		return peMachineI386, true
	default:
		return 0, false
	}
}

func peMachineName(m uint16) string {
	switch m {
	case peMachineAMD64:
		return "x64 (amd64)"
	case peMachineARM64:
		return "ARM64 (arm64)"
	case peMachineI386:
		return "x86 (386)"
	default:
		return fmt.Sprintf("0x%04x", m)
	}
}

// VerifyPEArchMatch verifies that a Windows PE binary (.exe or .dll) has a valid MZ/PE header
// whose IMAGE_FILE_HEADER.Machine matches the running process architecture (runtime.GOARCH).
func VerifyPEArchMatch(path string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	want, ok := expectedPEMachineForGOARCH(runtime.GOARCH)
	if !ok {
		return nil
	}
	return verifyPEArchAgainst(path, want)
}

func verifyPEArchAgainst(path string, want uint16) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var dos [64]byte
	if _, err := f.ReadAt(dos[:], 0); err != nil {
		return fmt.Errorf("invalid PE header in %s: %w", filepath.Base(path), err)
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return fmt.Errorf("%s is not a valid Windows PE binary", filepath.Base(path))
	}
	peOff := int64(binary.LittleEndian.Uint32(dos[60:64]))
	if peOff < 64 || peOff > 1<<20 {
		return fmt.Errorf("%s has corrupt PE header offset", filepath.Base(path))
	}
	var peHdr [6]byte
	if _, err := f.ReadAt(peHdr[:], peOff); err != nil {
		return fmt.Errorf("cannot read PE signature in %s: %w", filepath.Base(path), err)
	}
	if peHdr[0] != 'P' || peHdr[1] != 'E' || peHdr[2] != 0 || peHdr[3] != 0 {
		return fmt.Errorf("%s has invalid PE signature", filepath.Base(path))
	}
	got := binary.LittleEndian.Uint16(peHdr[4:6])
	if got != want {
		return fmt.Errorf("несовпадение архитектуры %s: файл собран под %s, требуется %s",
			filepath.Base(path), peMachineName(got), peMachineName(want))
	}
	return nil
}
