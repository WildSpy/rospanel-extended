package nodeapi

import (
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"

	"golang.org/x/net/icmp"
)

var pingRangeMu sync.Mutex
var errRestoreRange = errors.New("ping_group_range restore failed")

// Only open the socket inside the temporary root-group window. Never hold
// the permission while sending packets or waiting for the remote host.
func temporaryPing(path string, open func() (*icmp.PacketConn, error)) (conn *icmp.PacketConn, result error) {
	pingRangeMu.Lock()
	defer pingRangeMu.Unlock()
	read := func() (string, error) {
		b, err := os.ReadFile(path)
		return strings.Join(strings.Fields(string(b)), " "), err
	}
	before, err := read()
	if err != nil || before != "1 0" {
		return nil, os.ErrPermission
	}
	if err = os.WriteFile(path, []byte("0 0\n"), 0600); err != nil {
		return nil, err
	}
	defer func() {
		current, restoreErr := read()
		if restoreErr == nil && current == "0 0" {
			restoreErr = os.WriteFile(path, []byte("1 0\n"), 0600)
		}
		if restoreErr != nil {
			if conn != nil {
				conn.Close()
			}
			slog.Error("failed to restore ping_group_range", "err", restoreErr)
			conn, result = nil, errRestoreRange
		}
	}()
	return open()
}
