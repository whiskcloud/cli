//purity:shell

package api

import "time"

func retryWait(attempt int, safe bool, status int, retryAfter string, jitter float64, now time.Time) (time.Duration, bool) {
	asked, given := parseRetryAfter(retryAfter, now)
	return retryWaitFor(attempt, safe, status, asked, given, jitter)
}
