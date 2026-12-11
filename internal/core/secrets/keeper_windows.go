//go:build windows

package secrets

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	advapi32        = syscall.NewLazyDLL("advapi32.dll")
	procCredWriteW  = advapi32.NewProc("CredWriteW")
	procCredReadW   = advapi32.NewProc("CredReadW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree    = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric       = 1
	credPersistEnterprise = 3
	winErrorNotFound      = syscall.Errno(1168)
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        [2]uint32
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type windowsKeeper struct {
	service string
}

// SystemKeeper returns the Windows Credential Manager keeper matching mygo.Secrets.
func SystemKeeper(service string) Keeper {
	return windowsKeeper{service: service}
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func credErr(op string, err error) error {
	if errors.Is(err, winErrorNotFound) {
		return ErrNotFound
	}
	return fmt.Errorf("credential manager: %s: %w", op, err)
}

func (k windowsKeeper) Get(key string) ([]byte, error) {
	target := utf16Ptr(k.service + "/" + key)
	var p uintptr
	r, _, err := procCredReadW.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(target)
	if r == 0 {
		return nil, credErr("read", err)
	}
	defer procCredFree.Call(p)
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	c := (*winCredential)(base)
	if c.CredentialBlobSize == 0 || c.CredentialBlob == nil {
		return []byte{}, nil
	}
	return append([]byte(nil), unsafe.Slice(c.CredentialBlob, c.CredentialBlobSize)...), nil
}

func (k windowsKeeper) Set(key string, value []byte) error {
	target := utf16Ptr(k.service + "/" + key)
	user := utf16Ptr(key)
	c := winCredential{
		Type:               credTypeGeneric,
		TargetName:         target,
		Persist:            credPersistEnterprise,
		UserName:           user,
		CredentialBlobSize: uint32(len(value)),
	}
	if len(value) > 0 {
		c.CredentialBlob = &value[0]
	}
	r, _, err := procCredWriteW.Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(target)
	runtime.KeepAlive(user)
	runtime.KeepAlive(value)
	if r == 0 {
		return credErr("write", err)
	}
	return nil
}

func (k windowsKeeper) Delete(key string) error {
	target := utf16Ptr(k.service + "/" + key)
	r, _, err := procCredDeleteW.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
	runtime.KeepAlive(target)
	if r == 0 {
		if err := credErr("delete", err); !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}
