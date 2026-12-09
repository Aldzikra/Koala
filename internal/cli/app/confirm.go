package app

import (
	"context"
	"encoding/json"
)

// ConfirmRequest asks the UI goroutine to approve a tool call.
type ConfirmRequest struct {
	Tool  string
	Args  json.RawMessage
	Reply chan bool
	Slash string // the command that asked, when it was not the model
}

// AskUser hands a permission request to the UI and waits for the answer.
func AskUser(ctx context.Context, confirms chan<- ConfirmRequest, req ConfirmRequest) bool {
	req.Reply = make(chan bool, 1)
	select {
	case confirms <- req:
	case <-ctx.Done():
		return false
	}
	select {
	case ok := <-req.Reply:
		return ok
	case <-ctx.Done():
		return false
	}
}
