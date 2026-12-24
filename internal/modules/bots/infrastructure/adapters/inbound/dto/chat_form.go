package dto

import (
	"fmt"
	"net/http"
	"strings"
)

// ChatForm is the message the chat form sends. SessionID is empty for a new conversation. The message keeps its text as typed:
// the use case decides what is blank.
type ChatForm struct {
	SessionID string
	Message   string
}

// DecodeChatForm reads the chat form of a request.
func DecodeChatForm(r *http.Request) (ChatForm, error) {
	if err := r.ParseForm(); err != nil {
		return ChatForm{}, fmt.Errorf("read the chat form: %w", err)
	}
	return ChatForm{
		SessionID: strings.TrimSpace(r.PostForm.Get("session_id")),
		Message:   r.PostForm.Get("message"),
	}, nil
}
