//go:build windows

package rpccli

import (
	"context"
	"errors"
)

// Windows clients do not self-update: installedPath refuses first, and a
// running .exe cannot be replaced in place. Windows nodes are installed from
// max3 with `just install-windows-client`.
func lockClientUpdate(context.Context, string) (func(), error) {
	return nil, errors.New("self-update is not supported on windows")
}
