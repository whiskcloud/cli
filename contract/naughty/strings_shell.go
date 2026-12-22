//purity:shell

package naughty

import "os"

func Strings() []string {
	return pick(os.Getenv("WHISK_TESTS") == "full")
}
