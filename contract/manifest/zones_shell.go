//purity:shell

package manifest

import (
	"time"

	"github.com/whisk-run/contract/over"
)

func unknownZones(functions []Function) []string {
	return over.Keep(over.Map(functions, func(f Function) string { return f.TZ }), func(zone string) bool {
		_, err := time.LoadLocation(zone)
		return err != nil
	})
}
