//go:build !linux

package btguard

import (
	"context"
	"errors"
)

func listen(context.Context, func([]byte)) error { return errors.ErrUnsupported }
