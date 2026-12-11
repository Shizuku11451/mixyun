//go:build !linux && !darwin && !windows

package secrets

import "errors"

type unsupportedKeeper struct{}

func SystemKeeper(string) Keeper { return unsupportedKeeper{} }

func (unsupportedKeeper) Get(string) ([]byte, error) { return nil, errors.ErrUnsupported }
func (unsupportedKeeper) Set(string, []byte) error   { return errors.ErrUnsupported }
func (unsupportedKeeper) Delete(string) error        { return errors.ErrUnsupported }
