//go:build windows

package secrets

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var userSealer sealer = dpapi{}

const errNoLogonSession = syscall.Errno(1312)

func unavailable(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, errNoLogonSession)
}

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
)

const cryptprotectUIForbidden = 0x1

type dataBlob struct {
	size uint32
	data *byte
}

func blobOf(b []byte) dataBlob { return dataBlob{size: uint32(len(b)), data: unsafe.SliceData(b)} }

type dpapi struct{}

func (dpapi) protect(data, purpose []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("dpapi: nothing to seal")
	}
	return cryptData(procCryptProtectData, data, purpose)
}

func (dpapi) unprotect(sealed, purpose []byte) ([]byte, error) {
	return cryptData(procCryptUnprotectData, sealed, purpose)
}

func cryptData(proc *syscall.LazyProc, in, purpose []byte) ([]byte, error) {
	inBlob, entropy := blobOf(in), blobOf(purpose)
	var out dataBlob
	r, _, err := proc.Call(uintptr(unsafe.Pointer(&inBlob)), 0, uintptr(unsafe.Pointer(&entropy)), 0, 0,
		cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(in)
	runtime.KeepAlive(purpose)
	if r == 0 {
		return nil, fmt.Errorf("dpapi: %w", err)
	}
	buf := unsafe.Slice(out.data, out.size)
	data := append([]byte(nil), buf...)
	clear(buf)
	syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.data)))
	return data, nil
}
