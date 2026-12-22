//purity:shell

package run

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

func Command(ctx context.Context, timeout time.Duration, name string, args ...string) *Cmd {
	unbounded := lacksDeadline(timeout)
	if unbounded {
		panic("run.Command: a command needs a deadline")
	}
	bounded, cancel := context.WithTimeout(ctx, timeout)
	cmd := exec.CommandContext(bounded, name, args...)
	group(cmd)
	cmd.WaitDelay = 5 * time.Second
	return &Cmd{Cmd: cmd, cancel: cancel}
}

func (c *Cmd) done() { c.once.Do(c.cancel) }

func (c *Cmd) Run() error {
	defer c.done()
	return c.Cmd.Run()
}

func (c *Cmd) Wait() error {
	defer c.done()
	return c.Cmd.Wait()
}

func (c *Cmd) Start() error {
	if err := c.Cmd.Start(); err != nil {
		c.done()
		return err
	}
	return nil
}

func (c *Cmd) Release() { c.done() }

func (c *Cmd) Output() ([]byte, error) {
	if c.Stdout != nil {
		return nil, errors.New("run: Stdout already set")
	}
	out, stderr := &capped{}, &capped{}
	c.Stdout = out
	if c.Stderr == nil {
		c.Stderr = stderr
	}
	err := c.Run()
	if exit := exitOf(err); exit != nil {
		exit.Stderr = stderr.Bytes()
	}
	return out.Bytes(), wholeAnswer(out.isCut(), err)
}

func exitOf(err error) *exec.ExitError {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return nil
	}
	return exit
}

func (c *Cmd) CombinedOutput() ([]byte, error) {
	if c.Stdout != nil || c.Stderr != nil {
		return nil, errors.New("run: Stdout or Stderr already set")
	}
	out := &capped{}
	c.Stdout, c.Stderr = out, out
	err := c.Run()
	return out.Bytes(), err
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fits := fitting(p, c.buf.Len())
	c.buf.Write(fits)
	c.cut = c.cut || len(fits) < len(p)
	return len(p), nil
}

func (c *capped) isCut() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cut
}

func (c *capped) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return bytes.Clone(c.buf.Bytes())
}

func Process(ctx context.Context, name string, args ...string) *Cmd {
	cancellable, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(cancellable, name, args...)
	group(cmd)
	cmd.WaitDelay = 5 * time.Second
	return &Cmd{Cmd: cmd, cancel: cancel}
}
