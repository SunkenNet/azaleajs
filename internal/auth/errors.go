package auth

import (
	"errors"
	"fmt"
)

// The error texts match azalea-auth's so messages built on them read the
// same in both builds.

var ErrDoesNotOwnGame = errors.New("The Minecraft API is indicating that you don't own the game. If you're using Xbox Game Pass, set `check_ownership` to false in the auth options.")

var ErrAuthenticationTimedOut = errors.New("Authentication timed out")

type Stage int

const (
	StageGetMicrosoftAuthToken Stage = iota
	StageRefreshMicrosoftAuthToken
	StageGetXboxLiveAuthToken
	StageGetMinecraftProfile
	StageCheckOwnership
	StageGetMinecraftAuthToken
	StageGetXboxLiveAuth
)

var stageTexts = [...]string{
	StageGetMicrosoftAuthToken:     "Error getting Microsoft auth token",
	StageRefreshMicrosoftAuthToken: "Error refreshing Microsoft auth token",
	StageGetXboxLiveAuthToken:      "Error getting Xbox Live auth token",
	StageGetMinecraftProfile:       "Error getting Minecraft profile",
	StageCheckOwnership:            "Error checking ownership",
	StageGetMinecraftAuthToken:     "Error getting Minecraft auth token",
	StageGetXboxLiveAuth:           "Error authenticating with Xbox Live",
}

func (stage Stage) String() string {
	if stage >= 0 && int(stage) < len(stageTexts) {
		return stageTexts[stage]
	}
	return fmt.Sprintf("Stage(%d)", int(stage))
}

type AuthError struct {
	Stage Stage
	Err   error
}

func (e *AuthError) Error() string { return e.Stage.String() + ": " + e.Err.Error() }

func (e *AuthError) Unwrap() error { return e.Err }

func stageError(stage Stage, err error) error { return &AuthError{Stage: stage, Err: err} }

type HTTPError struct{ Err error }

func (e *HTTPError) Error() string { return "Http error: " + e.Err.Error() }

func (e *HTTPError) Unwrap() error { return e.Err }

type JSONError struct{ Err error }

func (e *JSONError) Error() string { return "Error parsing JSON: " + e.Err.Error() }

func (e *JSONError) Unwrap() error { return e.Err }

type InvalidExpiryDateError struct{ Detail string }

func (e *InvalidExpiryDateError) Error() string { return "Invalid expiry date: " + e.Detail }

type DecodeError struct{ Err error }

func (e *DecodeError) Error() string { return "error decoding response body: " + e.Err.Error() }

func (e *DecodeError) Unwrap() error { return e.Err }

var (
	ErrMultiplayerDisabled    = errors.New("Multiplayer is not enabled for this account")
	ErrBanned                 = errors.New("This account has been banned from multiplayer")
	ErrAuthServersUnreachable = errors.New("The authentication servers are currently not reachable")
	ErrInvalidSession         = errors.New("Invalid or expired session")
	ErrForbiddenOperation     = errors.New("Forbidden operation (expired session?)")
	ErrRateLimited            = errors.New("RateLimiter disallowed request")
)

type SessionHTTPError struct{ Err error }

func (e *SessionHTTPError) Error() string {
	return "Error sending HTTP request to sessionserver: " + e.Err.Error()
}

func (e *SessionHTTPError) Unwrap() error { return e.Err }

type UnknownSessionError struct{ Name string }

func (e *UnknownSessionError) Error() string { return "Unknown sessionserver error: " + e.Name }

type UnexpectedResponseError struct {
	StatusCode int
	Body       string
}

func (e *UnexpectedResponseError) Error() string {
	return fmt.Sprintf("Unexpected response from sessionserver (status code %d): %s", e.StatusCode, e.Body)
}

type CacheErrorKind int

const (
	CacheRead CacheErrorKind = iota
	CacheWrite
	CacheMkDir
	CacheParse
)

type CacheError struct {
	Kind CacheErrorKind
	Err  error
}

func (e *CacheError) Error() string {
	switch e.Kind {
	case CacheRead:
		return "Failed to read cache file: " + e.Err.Error()
	case CacheWrite:
		return "Failed to write cache file: " + e.Err.Error()
	case CacheMkDir:
		return "Failed to create cache file directory: " + e.Err.Error()
	}
	return "Failed to parse cache file: " + e.Err.Error()
}

func (e *CacheError) Unwrap() error { return e.Err }
