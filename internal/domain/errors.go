// Package domain holds the pharmacy's core concepts (medicine, batch, sale...)
// and the business rules that do not depend on the database or the GUI.
package domain

import (
	"errors"
	"strings"
)

// Sentinel errors. Callers test for them with errors.Is.
var (
	ErrNotFound           = errors.New("record not found")
	ErrForbidden          = errors.New("you do not have permission to do that")
	ErrUnauthenticated    = errors.New("please log in first")
	ErrInvalidCredentials = errors.New("incorrect username or password")
	ErrInsufficientStock  = errors.New("insufficient stock")
	ErrBatchNotSellable   = errors.New("batch cannot be sold")
	ErrConflict           = errors.New("conflict with existing data")
	ErrValidation         = errors.New("validation failed")
)

// ValidationError lists every problem found, so a form can show all of them
// at once instead of one at a time.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string { return strings.Join(e.Problems, "; ") }

// Is lets errors.Is(err, ErrValidation) match any ValidationError.
func (e *ValidationError) Is(target error) bool { return target == ErrValidation }

// validator collects problems; err() returns nil when there were none.
type validator struct{ problems []string }

func (v *validator) check(ok bool, msg string) {
	if !ok {
		v.problems = append(v.problems, msg)
	}
}

func (v *validator) err() error {
	if len(v.problems) == 0 {
		return nil
	}
	return &ValidationError{Problems: v.problems}
}

// NewValidationError builds a ValidationError from a single message.
func NewValidationError(msg string) error { return &ValidationError{Problems: []string{msg}} }
