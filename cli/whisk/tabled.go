package whisk

import "time"

type tabledText struct {
	Before string
	Header []string
	Rows   [][]string
	After  string
}

func inZone(loc *time.Location, t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

func atIn(loc *time.Location, t time.Time) string {
	return inZone(loc, &t)
}
