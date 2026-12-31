package gobale

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors returned by the library
var (
	ErrNoChat              = errors.New("gobale: missing chat destination")
	ErrEmptyMessage        = errors.New("gobale: nothing to send")
	ErrFileTooLarge        = errors.New("gobale: file exceeds Bale upload limit")
	ErrReaderConsumed      = errors.New("gobale: FileReader source was already consumed")
	ErrCallbackDataTooLong = errors.New("gobale: callback_data exceeds 64 bytes")
	ErrBusinessUnsupported = errors.New("gobale: not supported by the business API (private chats, file_id media and basic send methods only)")
	ErrInvalidToken        = errors.New("gobale: bot token format is invalid")
	ErrInvalidPhone        = errors.New("gobale: phone number must look like 989123456789")
	ErrBadInitData         = errors.New("gobale: mini app initData is invalid")
	ErrExpiredInitData     = errors.New("gobale: mini app initData has expired")

	ErrConflictingContent   = errors.New("gobale: conflicting content kinds in one chain")
	ErrConflictingKeyboards = errors.New("gobale: a message can carry only one keyboard (inline, reply menu or explicit markup)")
	ErrCaptionNeedsMedia    = errors.New("gobale: Caption() only works with media messages")
	ErrCaptionTooLong       = errors.New("gobale: caption exceeds 4096 characters")
	ErrInvalidButton        = errors.New("gobale: invalid keyboard button")
	ErrInvalidLocation      = errors.New("gobale: invalid location")
	ErrInvalidContact       = errors.New("gobale: invalid contact")
)

// APIError is returned when Bale answers with ok=false
type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  int
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("bale api %s: %d %s", e.Method, e.Code, e.Description)
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(" (retry after %ds)", e.RetryAfter)
	}
	return msg
}

// IsAPIError unwraps err into an APIError when possible
func IsAPIError(err error) (*APIError, bool) {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae, true
	}
	return nil, false
}

// IsRateLimited reports whether Bale rejected the call for exceeding rate limits
func IsRateLimited(err error) bool {
	ae, ok := IsAPIError(err)
	return ok && ae.Code == 429
}

// IsForbidden reports whether the bot was blocked or lacks rights for the chat
func IsForbidden(err error) bool {
	ae, ok := IsAPIError(err)
	return ok && ae.Code == 403
}

// isNotModified detects harmless "message is not modified" edit errors
func isNotModified(err error) bool {
	ae, ok := IsAPIError(err)
	return ok && strings.Contains(strings.ToLower(ae.Description), "not modified")
}
