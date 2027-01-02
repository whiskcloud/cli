package words

import (
	"strconv"
	"strings"
)

type Number interface {
	~int | ~int32 | ~int64 | ~uint | ~uint32 | ~uint64
}

func Pick[N Number](n N, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func Count[N Number](n N, one, many string) string {
	return strconv.FormatInt(int64(n), 10) + " " + Pick(n, one, many)
}

func Counted[N Number](n N, word string) string {
	return Count(n, word, word+"s")
}

func Possessive(name string) string {
	if strings.HasSuffix(strings.ToLower(name), "s") {
		return name + "'"
	}
	return name + "'s"
}

func Grouped(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	return Grouped(digits[:len(digits)-3]) + "," + digits[len(digits)-3:]
}
