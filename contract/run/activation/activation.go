package activation

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const firstFD = 3

type Env struct {
	PID, FDs, Names string
	Self            int
}

func Pick(e Env, name string) (int, bool, error) {
	if e.FDs == "" {
		return 0, false, nil
	}
	if pid, err := strconv.Atoi(e.PID); err != nil || pid != e.Self {
		return 0, false, nil
	}
	n, err := strconv.Atoi(e.FDs)
	if err != nil || n < 0 {
		return 0, false, fmt.Errorf("LISTEN_FDS %q is not a count", e.FDs)
	}
	if n == 0 {
		return 0, false, nil
	}
	if e.Names == "" {
		if n == 1 {
			return firstFD, true, nil
		}
		return 0, false, fmt.Errorf("systemd passed %d sockets without names, so none is known to be %q", n, name)
	}
	names := strings.Split(e.Names, ":")
	if len(names) != n {
		return 0, false, fmt.Errorf("LISTEN_FDS is %d but LISTEN_FDNAMES names %d", n, len(names))
	}
	for i, got := range names {
		if got == name {
			return firstFD + i, true, nil
		}
	}
	return 0, false, fmt.Errorf("systemd passed the sockets %q and none is named %q", e.Names, name)
}

type Listener struct {
	net.Listener
	open    sync.WaitGroup
	stopped atomic.Bool
}

type trackedConn struct {
	net.Conn
	once sync.Once
	done func()
}
