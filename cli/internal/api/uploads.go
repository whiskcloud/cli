package api

import (
	"time"

	"github.com/whisk-run/contract/apitypes"
)

type Upload = apitypes.Upload

type UploadAuthorisation = apitypes.UploadAuthorisation

type UploadParts = apitypes.UploadParts

type UploadPart = apitypes.UploadPartState

const partWindow = 30 * time.Minute

type PartError struct {
	Status int
	Err    error
}

func (e *PartError) Error() string { return e.Err.Error() }
func (e *PartError) Unwrap() error { return e.Err }
