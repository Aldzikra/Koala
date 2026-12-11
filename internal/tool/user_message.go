// user_message.go lets a tool check what the user actually asked, as opposed
// to what the model claims.
package tool

import "context"

type userMessageKey struct{}

// WithUserMessage attaches the user's message of the current turn.
func WithUserMessage(ctx context.Context, message string) context.Context {
	return context.WithValue(ctx, userMessageKey{}, message)
}

func userMessage(ctx context.Context) string {
	message, _ := ctx.Value(userMessageKey{}).(string)
	return message
}
