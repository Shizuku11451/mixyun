//go:build !windows

package secrets

import "errors"

var userSealer sealer

func unavailable(err error) bool { return errors.Is(err, errors.ErrUnsupported) }
