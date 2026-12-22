//purity:shell

package whisk

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/whisk-run/contract/over"

	"github.com/whisk-run/cli/internal/output"
)

func parseCallBatchLine(n int, raw []byte) callBatchItem {
	var r callBatchRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode(&r)
	return batchItemOf(n, r, err, batchDataOf(r.Data))
}

func batchDataOf(raw json.RawMessage) batchData {
	var text string
	textErr := json.Unmarshal(raw, &text)
	var compact bytes.Buffer
	err := json.Compact(&compact, raw)
	return batchData{text: text, isText: textErr == nil, compact: compact.Bytes(), err: err}
}

func callBatchResult(it callBatchItem, a callAnswer, err error) map[string]any {
	var known *output.Error
	_ = errors.As(err, &known)
	return batchResultOf(it, a, err, known)
}

func (s *session) openCallBatch(from string) (io.ReadCloser, error) {
	piped := from == "-"
	if piped {
		return io.NopCloser(s.env.Stdin), nil
	}
	f, err := os.Open(underDir(s.env.Dir, from))
	if err != nil {
		return nil, unreadableBatchFile(from, err)
	}
	return f, nil
}

func batchLine(n int, line []byte) callBatchItem {
	blank := len(line) == 0
	if blank {
		return callBatchItem{}
	}
	return parseCallBatchLine(n, line)
}

func (s *session) readCallBatch(from string) ([]callBatchItem, error) {
	r, err := s.openCallBatch(from)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), callBatchLineMax)
	lines := over.Unfold(1, func(n int) (callBatchItem, int, bool) {
		more := sc.Scan()
		return batchLine(n, bytes.TrimSpace(sc.Bytes())), n + 1, more
	})
	return readBatch(from, lines, sc.Err())
}
