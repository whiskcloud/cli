//purity:shell

package output

import (
	"encoding/json"
	"fmt"
	"io"
)

func (p Printer) Result(v map[string]any, human func(w io.Writer)) {
	if p.JSON {
		writeJSON(p.Out, withNotices(envelope(p.Version, v), p.Update.Notice(), p.Security.All()))
		return
	}
	if human != nil {
		human(p.Out)
	}
}

func (p Printer) Line(v any, text string) {
	form := lineFormOf(p.JSON, text)
	if form.json {
		writeJSON(p.Out, v)
		return
	}
	if form.silent {
		return
	}
	fmt.Fprintln(p.Out, text)
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (p Printer) Block(w io.Writer, e *Error) {
	for _, line := range p.blockLines(e) {
		fmt.Fprintln(w, line)
	}
}

func (p Printer) Progress(format string, args ...any) {
	if p.Quiet {
		return
	}
	fmt.Fprintf(p.Err, format+"\n", args...)
}

func (p Printer) Fail(err error) int {
	e := printed(err)
	if p.JSON {
		writeJSON(p.Out, withNotices(e.Body(), p.Update.Notice(), p.Security.All()))
	} else {
		p.Block(p.Err, e)
	}
	return ExitCode(e)
}

func (p Printer) Table(w io.Writer, header []string, rows [][]string) {
	widths := columnWidths(header, rows)
	fmt.Fprintln(w, p.paint("1", tableLine(widths, header)))
	for _, r := range rows {
		fmt.Fprintln(w, tableLine(widths, r))
	}
}
