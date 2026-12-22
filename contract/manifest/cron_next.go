package manifest

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
)

type cronSets struct {
	minute, hour, dom, month, dow [64]bool
	domStar, dowStar              bool
}

func parseCronSets(expr string) (cronSets, bool) {
	if CheckCron(expr) != nil {
		return cronSets{}, false
	}
	fields := strings.Fields(expr)
	days := fieldSet(cronFields[4], fields[4])
	return cronSets{
		minute:  fieldSet(cronFields[0], fields[0]),
		hour:    fieldSet(cronFields[1], fields[1]),
		dom:     fieldSet(cronFields[2], fields[2]),
		month:   fieldSet(cronFields[3], fields[3]),
		dow:     cronSet(func(v int) bool { return days[v] || v == 0 && days[7] }),
		domStar: fields[2] == "*",
		dowStar: fields[4] == "*",
	}, true
}

func cronSet(has func(int) bool) [64]bool {
	return [64]bool(over.MapAt(make([]struct{}, 64), func(v int, _ struct{}) bool { return has(v) }))
}

type cronSteps struct{ from, to, step int }

func (r cronSteps) holds(v int) bool { return v >= r.from && v <= r.to && (v-r.from)%r.step == 0 }

func fieldSet(spec cronField, field string) [64]bool {
	parts := over.Map(strings.Split(field, ","), func(part string) cronSteps { return fieldSteps(spec, part) })
	return cronSet(func(v int) bool { return slices.ContainsFunc(parts, func(r cronSteps) bool { return r.holds(v) }) })
}

func fieldSteps(spec cronField, part string) cronSteps {
	rangePart, stepText, hasStep := strings.Cut(part, "/")
	step := stepSize(spec, stepText, hasStep)
	if rangePart == "*" {
		return cronSteps{spec.min, spec.max, step}
	}
	a, b, isRange := strings.Cut(rangePart, "-")
	lo, _ := strconv.Atoi(a)
	switch {
	case isRange:
		hi, _ := strconv.Atoi(b)
		return cronSteps{lo, hi, step}
	case hasStep:
		return cronSteps{lo, spec.max, step}
	}
	return cronSteps{lo, lo, step}
}

func stepSize(spec cronField, text string, given bool) int {
	if !given {
		return 1
	}
	n, _ := strconv.Atoi(text)
	return min(n, spec.max+1)
}

func (s cronSets) dayMatches(t time.Time) bool {
	dom := s.dom[t.Day()]
	dow := s.dow[int(t.Weekday())]
	switch {
	case s.domStar && s.dowStar:
		return true
	case s.domStar:
		return dow
	case s.dowStar:
		return dom
	default:
		return dom || dow
	}
}

func NextCron(expr string, loc *time.Location, after time.Time) (time.Time, bool) {
	sets, ok := parseCronSets(expr)
	if !ok {
		return time.Time{}, false
	}
	zone := cmp.Or(loc, time.UTC)
	start := after.In(zone).Truncate(time.Minute).Add(time.Minute)
	limit := start.AddDate(5, 0, 0)
	found := over.While(start,
		func(t time.Time) bool { return t.Before(limit) && !sets.names(t) },
		func(t time.Time) time.Time { return onward(t, sets.later(t, zone)) })
	if found.Before(limit) {
		return found, true
	}
	return time.Time{}, false
}

func (s cronSets) names(t time.Time) bool {
	return s.month[int(t.Month())] && s.dayMatches(t) && s.hour[t.Hour()] && s.minute[t.Minute()]
}

func onward(t, next time.Time) time.Time {
	if next.After(t) {
		return next
	}
	return t.Add(time.Minute)
}

func (s cronSets) later(t time.Time, loc *time.Location) time.Time {
	switch {
	case !s.month[int(t.Month())]:
		return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
	case !s.dayMatches(t):
		return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
	case !s.hour[t.Hour()]:
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
	}
	return t.Add(time.Minute)
}

func SpacedCron(expr string, minMinutes int) (spaced string, changed bool) {
	if minMinutes <= 1 {
		return expr, false
	}
	prefix, rest := splitZone(strings.TrimSpace(expr))
	sets, ok := parseCronSets(rest)
	if !ok {
		return expr, false
	}
	all := over.Keep(over.MapAt(make([]struct{}, 60), func(m int, _ struct{}) int { return m }), func(m int) bool { return sets.minute[m] })
	kept := spacedMinutes(all, min(minMinutes, 60))
	if len(kept) == len(all) {
		return expr, false
	}
	minutes := strings.Join(over.Map(kept, strconv.Itoa), ",")
	return prefix + strings.Join(slices.Concat([]string{minutes}, strings.Fields(rest)[1:]), " "), true
}

func splitZone(expr string) (string, string) {
	if first, after, ok := strings.Cut(expr, " "); ok && (strings.HasPrefix(first, "TZ=") || strings.HasPrefix(first, "CRON_TZ=")) {
		return first + " ", strings.TrimSpace(after)
	}
	return "", expr
}

func spacedMinutes(all []int, gap int) []int {
	apart := over.Fold(all, []int(nil), func(kept []int, m int) []int {
		if len(kept) == 0 || m-kept[len(kept)-1] >= gap {
			return slices.Concat(kept, []int{m})
		}
		return kept
	})
	return over.While(apart,
		func(kept []int) bool { return len(kept) > 1 && kept[0]+60-kept[len(kept)-1] < gap },
		func(kept []int) []int { return kept[:len(kept)-1] })
}
