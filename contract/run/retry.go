package run

import (
	"errors"
)

type retryable struct{ err error }

func (r retryable) Error() string { return r.err.Error() }
func (r retryable) Unwrap() error { return r.err }

func Retryable(err error) error {
	if err == nil {
		return nil
	}
	return retryable{err}
}

func IsRetryable(err error) bool {
	var r retryable
	return errors.As(err, &r)
}

func lastWord(err error, try, attempts int) bool {
	return err == nil || !IsRetryable(err) || try == attempts
}

type noWaits struct{}

var ErrQuiet = errors.New("the stream went quiet")
