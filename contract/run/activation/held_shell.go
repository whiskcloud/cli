//purity:shell

package activation

import (
	"fmt"
	"net"
	"os"
)

func Held(name string) (net.Listener, bool, error) {
	fd, ok, err := Pick(Env{PID: os.Getenv("LISTEN_PID"), FDs: os.Getenv("LISTEN_FDS"), Names: os.Getenv("LISTEN_FDNAMES"), Self: os.Getpid()}, name)
	if err != nil || !ok {
		return nil, false, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	lis, err := net.FileListener(f)
	if err != nil {
		return nil, false, fmt.Errorf("socket %q from systemd: %w", name, err)
	}
	return lis, true, nil
}
