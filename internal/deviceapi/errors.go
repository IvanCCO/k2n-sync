package deviceapi

import (
	"errors"
	"time"
)

var (
	ErrAuth            = errors.New("access revoked, run k2n-sync pair")
	ErrPlan            = errors.New("an active plan is required")
	ErrUpdate          = errors.New("update required, run k2n-sync update")
	ErrAlreadyImported = errors.New("highlights already imported")
	ErrMismatch        = errors.New("highlights changed, reading the file again")
	// ErrImportGone means the server no longer has the import the app is
	// delivering, or it is not finished: upload the file again.
	ErrImportGone = errors.New("checking your highlights again")

	ErrOffline  = errors.New("server unavailable")
	ErrResponse = errors.New("unexpected server response")
	ErrPending  = errors.New("waiting for confirmation")
	ErrExpired  = errors.New("code denied or expired")
	ErrSite     = errors.New("use an HTTPS origin, or HTTP on loopback")
)

// RateLimitError is a 429; its value is how long to wait.
type RateLimitError time.Duration

func (RateLimitError) Error() string { return "rate limited" }

// RejectedError is a final refusal of this file, named by the server's code.
// Retrying the same file does not help.
type RejectedError string

func (r RejectedError) Error() string { return "file rejected (" + string(r) + ")" }

// incomplete is the number of parts the server holds after a complete call
// that found parts missing.
type incomplete int

func (incomplete) Error() string { return "missing parts" }
