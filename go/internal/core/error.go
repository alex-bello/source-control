package core

import "fmt"

type ErrorKind string

const (
	ErrorUsage          ErrorKind = "usage"
	ErrorDetection      ErrorKind = "detection"
	ErrorUnsupported    ErrorKind = "unsupported"
	ErrorMissing        ErrorKind = "missing"
	ErrorAuthentication ErrorKind = "authentication"
	ErrorNative         ErrorKind = "native"
	ErrorNormalize      ErrorKind = "normalize"
	ErrorVersion        ErrorKind = "version"
)

const (
	ExitUsage          = 2
	ExitDetection      = 3
	ExitUnsupported    = 4
	ExitMissing        = 5
	ExitAuthentication = 6
	ExitNative         = 7
	ExitNormalize      = 8
	ExitVersion        = 9
)

type Error struct {
	Kind    ErrorKind
	Message string
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return RedactText(e.Message)
	}
	if e.Cause != nil {
		return RedactText(e.Cause.Error())
	}
	return string(e.Kind)
}

func (e *Error) Unwrap() error { return e.Cause }

func NewError(kind ErrorKind, format string, args ...any) error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

func ExitCodeForKind(kind ErrorKind) int {
	switch kind {
	case ErrorUsage:
		return ExitUsage
	case ErrorDetection:
		return ExitDetection
	case ErrorUnsupported:
		return ExitUnsupported
	case ErrorMissing:
		return ExitMissing
	case ErrorAuthentication:
		return ExitAuthentication
	case ErrorNative:
		return ExitNative
	case ErrorNormalize:
		return ExitNormalize
	case ErrorVersion:
		return ExitVersion
	default:
		return ExitNative
	}
}
