//purity:shell

package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
)

func (m *mcpServer) handle(ctx context.Context, line []byte, send func(any)) (rpcResponse, bool) {
	plan := rpcPlanOf(json.Unmarshal, line, m.resources, m.tools, Version)
	if plan.Call != nil {
		result := m.call(ctx, plan.Call.Tool, plan.Call.Args, progressTo(plan.Call.Token, send))
		return withToolResult(plan, result), plan.Answer
	}
	return plan.Response, plan.Answer
}

func progressTo(token any, send func(any)) func(int, string) {
	reports := token != nil && send != nil
	if reports {
		return func(n int, message string) { send(progressNote(token, n, message)) }
	}
	return nil
}

func tapped(progress func(int, string), stdout, stderr *bytes.Buffer) (io.Writer, io.Writer) {
	if progress != nil {
		tap := &lineTap{progress: progress}
		return tap.writer(stdout), tap.writer(stderr)
	}
	return stdout, stderr
}

func (m *mcpServer) call(ctx context.Context, t mcpTool, arguments map[string]any, progress func(n int, message string)) map[string]any {
	argv, err := toolArgv(t, arguments)
	if err != nil {
		return toolFailure(err)
	}
	var stdout, stderr bytes.Buffer
	out, errw := tapped(progress, &stdout, &stderr)
	code := Run(ctx, argv, toolEnv(m.env, out, errw))
	return toolResult(code, stdout.String(), stderr.String(), argv)
}
