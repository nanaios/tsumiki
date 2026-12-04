package model

import (
	"errors"
	"fmt"
)

// Error codes shared by the MCP tools, the WebSocket protocol and the HTTP
// API. The first seven are the ones in the specification.
const (
	CodeNoModelSelected     = "NO_MODEL_SELECTED"
	CodeLockedByHuman       = "LOCKED_BY_HUMAN"
	CodeLockedByOtherClaude = "LOCKED_BY_OTHER_CLAUDE"
	CodeLockLost            = "LOCK_LOST"
	CodeNotFound            = "NOT_FOUND"
	CodeInvalidOp           = "INVALID_OP"
	CodeOutOfWorkspace      = "OUT_OF_WORKSPACE"

	// CodeLockedByClaude is returned to the editor (human side) when it tries
	// to edit while Claude holds the lock.
	CodeLockedByClaude = "LOCKED_BY_CLAUDE"
	// CodeNothingToUndo / CodeNothingToRedo are returned by undo and redo.
	CodeNothingToUndo = "NOTHING_TO_UNDO"
	CodeNothingToRedo = "NOTHING_TO_REDO"
	// CodeAlreadyExists is returned when creating a model whose file exists.
	CodeAlreadyExists = "ALREADY_EXISTS"
	// CodeNotImplemented is returned for features of a later phase (Java export).
	CodeNotImplemented = "NOT_IMPLEMENTED"
	// CodeNoWorkspace is returned by the MCP relay when no .tsumiki/ folder
	// was found above the project folder.
	CodeNoWorkspace = "NO_WORKSPACE"
	// CodeInternal is an unexpected failure (I/O error and the like).
	CodeInternal = "INTERNAL"
)

// Error is an error with a machine-readable code. OpIndex is the 0-based
// index of the failing operation in an ops array, or -1.
type Error struct {
	Code    string
	Message string
	OpIndex int
}

func (e *Error) Error() string {
	if e.OpIndex >= 0 {
		return fmt.Sprintf("%s: op %d: %s", e.Code, e.OpIndex, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Errf returns an *Error with OpIndex -1.
func Errf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), OpIndex: -1}
}

// OpErrf returns an *Error for the operation at index i.
func OpErrf(i int, code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), OpIndex: i}
}

// CodeOf returns the code of an *Error in err's chain, or CodeInternal.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}
