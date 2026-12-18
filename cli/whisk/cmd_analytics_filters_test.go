package whisk

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestAnalyticsFiltersByWhereAndWhatTheVisitorUsed(t *testing.T) {
	c := &cobra.Command{Use: "analytics"}
	addReadingFlags(c)
	addFilterFlags(c)
	c.Flags().String("by", "", "")
	c.Flags().Int("limit", 0, "")
	if err := c.Flags().Parse([]string{"--country", "US", "--region", "CA", "--city", "Austin", "--browser", "Chrome", "--os", "iOS", "--device", "mobile"}); err != nil {
		t.Fatal(err)
	}
	q := analyticsQueryOf(c.Flags())
	if q.Country != "US" || q.Region != "CA" || q.City != "Austin" || q.Browser != "Chrome" || q.OS != "iOS" || q.Device != "mobile" {
		t.Fatalf("got %+v", q)
	}
}
