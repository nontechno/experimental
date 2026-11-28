//go:build !linux

package discovery

import (
	"context"
	"fmt"
	"strconv"
)

func uintString(n uint64) string { return strconv.FormatUint(n, 10) }
func RunNamespaceHelper()        {}
func Scan(context.Context, string, bool) (Snapshot, error) {
	return Snapshot{}, fmt.Errorf("socket discovery requires Linux (/proc and NETLINK_SOCK_DIAG)")
}
