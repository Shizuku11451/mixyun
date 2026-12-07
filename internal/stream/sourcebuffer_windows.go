package stream

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"syscall"
)

func openSourceBuffer(dir string) (*os.File, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	name := filepath.Join(dir, ".mixyun-stream-"+rand.Text()+".tmp")
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	const (
		deleteAccess  = 0x00010000 // DELETE
		deleteOnClose = 0x04000000 // FILE_FLAG_DELETE_ON_CLOSE
		temporary     = 0x00000100 // FILE_ATTRIBUTE_TEMPORARY
		setSparse     = 0x000900c4 // FSCTL_SET_SPARSE
	)
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE|deleteAccess,
		syscall.FILE_SHARE_DELETE, nil, syscall.CREATE_NEW,
		temporary|deleteOnClose, 0)
	if err != nil {
		return nil, err
	}
	// Seeking far ahead may leave gaps. On NTFS mark them sparse so only
	// received data takes space. Other filesystems may decline this flag.
	var n uint32
	_ = syscall.DeviceIoControl(h, setSparse, nil, 0, nil, 0, &n, nil)
	return os.NewFile(uintptr(h), name), nil
}
