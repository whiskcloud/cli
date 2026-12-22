package api

import (
	"github.com/whisk-run/contract/apitypes"
)

type FeedbackInput = apitypes.FeedbackInput

type FeedbackReceipt = apitypes.FeedbackReceipt

type OwnFeedback = apitypes.OwnFeedback

type OwnFeedbackPage = apitypes.OwnFeedbackPage

type FeedbackQuery struct {
	Status string
	Kind   string
	Org    string
	Cursor string
	Limit  int
}
