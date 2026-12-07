//go:build !windows

package stream

import "os"

// Unlink the buffer while it is open so closing it or exiting frees it.
func openSourceBuffer(dir string) (*os.File, error) {
	f, err := os.CreateTemp(dir, ".mixyun-stream-*.tmp")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
