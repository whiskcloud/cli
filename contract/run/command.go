package run

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sync"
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

type written struct {
	fits []byte
	cut  bool
}

func writtenOf(p []byte, held int, cut bool) written {
	fits := p[:max(min(len(p), MaxOutput-held), 0)]
	return written{fits: fits, cut: cut || len(fits) < len(p)}
}

var ErrOutputCut = fmt.Errorf("run: the command printed more than %d bytes, so its answer is not whole", MaxOutput)

func wholeAnswer(cut bool, err error) error {
	if err == nil && cut {
		return ErrOutputCut
	}
	return err
}
