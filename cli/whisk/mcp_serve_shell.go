//purity:shell

package whisk

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
)

func newMCPServer(env Env, all bool) *mcpServer {
	return &mcpServer{env: env, resources: mcpResources(contract.SkillFiles()), tools: mcpToolsFor(newRoot(&session{env: env}), all)}
}

func mcpToolsFor(root *cobra.Command, all bool) []mcpTool {
	return offeredTools(mcpTools(root), all)
}

func mcpTools(root *cobra.Command) []mcpTool {
	return sortedTools(toolsUnder(root, nil))
}

func toolsUnder(cmd *cobra.Command, path []string) []mcpTool {
	skipped := mcpSkips(cmd.Hidden, path)
	if skipped {
		return nil
	}
	own := ownTools(cmd, path)
	below := lo.FlatMap(cmd.Commands(), func(sub *cobra.Command, _ int) []mcpTool {
		return toolsUnder(sub, slices.Concat(path, []string{sub.Name()}))
	})
	return slices.Concat(own, below)
}

func ownTools(cmd *cobra.Command, path []string) []mcpTool {
	offered := cmd.Runnable() && len(path) > 0
	if offered {
		return []mcpTool{toolOf(toolSourceOf(cmd, path))}
	}
	return nil
}

func toolSourceOf(cmd *cobra.Command, path []string) toolSource {
	useLine := cmd.UseLine()
	flags := slices.Concat(flagsOf(cmd.LocalFlags()), flagsOf(cmd.InheritedFlags()))
	return toolSource{Path: path, UseLine: useLine, Short: cmd.Short, Long: cmd.Long, Flags: lo.Map(flags, flagFactOf)}
}

func flagsOf(set *pflag.FlagSet) []*pflag.Flag {
	return slices.Collect(func(yield func(*pflag.Flag) bool) {
		set.VisitAll(func(f *pflag.Flag) { _ = yield(f) })
	})
}

func flagFactOf(f *pflag.Flag, _ int) flagFact {
	return flagFact{Name: f.Name, Type: f.Value.Type(), Usage: f.Usage, Hidden: f.Hidden}
}

type mcpSender struct {
	mu     sync.Mutex
	enc    *json.Encoder
	failed error
}

func (s *mcpSender) send(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.enc.Encode(v)
	s.failed = cmp.Or(s.failed, err)
}

type mcpInput struct {
	line []byte
	more bool
}

func nextInput(sc *bufio.Scanner) mcpInput {
	more := sc.Scan()
	return mcpInput{line: bytes.TrimSpace(sc.Bytes()), more: more}
}

type mcpSession struct {
	server *mcpServer
	sender *mcpSender
	calls  *mcpCalls
	wg     *sync.WaitGroup
}

func (m *mcpServer) session(sender *mcpSender) *mcpSession {
	return &mcpSession{server: m, sender: sender, calls: &mcpCalls{cancel: map[string]context.CancelFunc{}, cancelled: map[string]bool{}}, wg: &sync.WaitGroup{}}
}

func (m *mcpServer) serve(ctx context.Context, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	sender := &mcpSender{enc: enc}
	session := m.session(sender)
	over.While(nextInput(sc), func(i mcpInput) bool { return i.more }, func(i mcpInput) mcpInput {
		session.take(ctx, i.line)
		return nextInput(sc)
	})
	session.wg.Wait()
	return cmp.Or(sender.failed, sc.Err())
}

func (s mcpSession) take(ctx context.Context, line []byte) {
	route := routeOf(json.Unmarshal, line)
	switch route.Kind {
	case routeCancel:
		s.calls.stop(route.Cancels)
	case routeCall:
		s.spawn(ctx, route.ID, bytes.Clone(line))
	case routeHandle:
		resp, ok := s.server.handle(ctx, line, s.sender.send)
		if ok {
			s.sender.send(resp)
		}
	}
}

func (s mcpSession) spawn(ctx context.Context, id string, msg []byte) {
	callCtx, cancel := context.WithCancel(ctx)
	s.calls.start(id, cancel)
	s.wg.Add(1)
	run.Spawn(callCtx, "mcp tools/call", func(callCtx context.Context) error {
		defer s.wg.Done()
		defer cancel()
		err := run.Safely(callCtx, func(callCtx context.Context) error {
			resp, ok := s.server.handle(callCtx, msg, s.sender.send)
			s.answer(id, resp, ok)
			return nil
		})
		s.answerPanic(id, err)
		return err
	})
}

func (s mcpSession) answerPanic(id string, err error) {
	var p run.Panic
	panicked := errors.As(err, &p)
	if panicked {
		s.answer(id, panicResponse(json.RawMessage(id), p.Value), true)
	}
}

func (s mcpSession) answer(id string, resp rpcResponse, answers bool) {
	cancelled := s.calls.end(id)
	if answers && !cancelled {
		s.sender.send(resp)
	}
}
