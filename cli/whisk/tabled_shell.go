//purity:shell

package whisk

import (
	"io"
	"time"
)

func (s *session) printTabled(w io.Writer, v tabledText) {
	_, _ = io.WriteString(w, v.Before)
	if v.Rows != nil {
		s.printer.Table(w, v.Header, v.Rows)
	}
	_, _ = io.WriteString(w, v.After)
}

func localZone() *time.Location { return time.Local }
