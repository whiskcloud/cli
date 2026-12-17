package retry

import (
	"net/http"
	"strconv"
	"time"
)

type Curve struct {
	First time.Duration
	Most  time.Duration
}

func Delay(c Curve, attempt int) time.Duration {
	return min(doubled(c.First, min(max(attempt-1, 0), 62), c.Most), c.Most)
}

func doubled(d time.Duration, steps int, most time.Duration) time.Duration {
	if steps == 0 || d >= most || d <= 0 {
		return d
	}
	return doubled(d*2, steps-1, most)
}

func Spread(d time.Duration, key string, attempt int) time.Duration {
	half := d / 2
	if half <= 0 {
		return d
	}
	return half + time.Duration(fnv(key+"#"+strconv.Itoa(attempt), 0, fnvOffset)%uint64(half+1))
}

const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

func fnv(s string, i int, h uint64) uint64 {
	if i >= len(s) {
		return h
	}
	return fnv(s, i+1, (h^uint64(s[i]))*fnvPrime)
}

func Spaced(c Curve, attempt int, key string) time.Duration {
	return Spread(Delay(c, attempt), key, attempt)
}

func Unreached(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func Transient(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}
