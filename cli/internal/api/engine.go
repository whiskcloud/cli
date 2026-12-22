package api

import (
	"io"
)

const EngineDigestHeader = "X-Whisk-Sha256"

type Engine struct {
	Body    io.ReadCloser
	Digest  string
	Current bool
}
