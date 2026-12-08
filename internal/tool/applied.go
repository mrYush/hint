package tool

// AppliedError reports a bookkeeping failure after a file mutation was published.
// Retrying the mutation can apply it twice.
type AppliedError struct {
	Err error
}

func (e *AppliedError) Error() string {
	return "file edit applied; checkpoint finalization failed: " + e.Err.Error()
}

// Unwrap returns the underlying bookkeeping error.
func (e *AppliedError) Unwrap() error { return e.Err }
