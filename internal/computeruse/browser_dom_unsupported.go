//go:build !darwin || !cgo

package computeruse

import (
	"context"
	"encoding/json"
	"fmt"
)

func readBrowserDOM(_ context.Context, _ Request, _ string) (json.RawMessage, error) {
	return nil, fmt.Errorf("browser DOM snapshot is only supported on macOS")
}
