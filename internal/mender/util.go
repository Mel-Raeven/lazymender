package mender

import "fmt"

// sprint formats a value using fmt without importing fmt across many files.
func sprint(v any) string { return fmt.Sprintf("%v", v) }
