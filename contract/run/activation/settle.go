package activation

import "errors"

func settled(first, second, expected error) error {
	if first == nil && !errors.Is(second, expected) {
		return second
	}
	return first
}
