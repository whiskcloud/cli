package run

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

const MaxOutput = 1 << 20

type Cmd struct {
	*exec.Cmd
	cancel context.CancelFunc
	once   sync.Once
}

func (c *Cmd) String() string { return fmt.Sprint(c.Cmd) }

type capped struct {
	cut bool
	mu  sync.Mutex
	buf bytes.Buffer
}

func lacksDeadline(timeout time.Duration) bool { return timeout <= 0 }

func fitting(p []byte, held int) []byte {
	return p[:max(min(len(p), MaxOutput-held), 0)]
}

var ErrOutputCut = fmt.Errorf("run: the command printed more than %d bytes, so its answer is not whole", MaxOutput)

func wholeAnswer(cut bool, err error) error {
	if err == nil && cut {
		return ErrOutputCut
	}
	return err
}
