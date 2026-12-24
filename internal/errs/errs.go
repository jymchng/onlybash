// Package errs makes errors with little code at each call.
package errs

import "fmt"

// Errorf is fmt.Errorf as a plain call. Since Go 1.26 the compiler inlines
// fmt.Errorf, and with it errors.New, which took some 110 bytes of the binary
// at each of our calls (PRD-036).
//
//go:noinline
func Errorf(format string, args ...any) error { return fmt.Errorf(format, args...) }
