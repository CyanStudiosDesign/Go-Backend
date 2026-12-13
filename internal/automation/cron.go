package automation

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type cronField struct {
	values   map[int]bool
	wildcard bool
}

func parseCron(text string) ([]cronField, error) {
	parts := strings.Fields(text)
	if len(parts) != 5 {
		return nil, fmt.Errorf("cron requires five fields: minute hour day month weekday")
	}
	bounds := [][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	result := []cronField{}
	for i, part := range parts {
		f := cronField{map[int]bool{}, strings.HasPrefix(part, "*")}
		for _, entry := range strings.Split(part, ",") {
			step := 1
			split := strings.Split(entry, "/")
			if len(split) > 2 {
				return nil, fmt.Errorf("invalid cron step")
			}
			if len(split) == 2 {
				var err error
				step, err = strconv.Atoi(split[1])
				if err != nil || step < 1 || step > 60 {
					return nil, fmt.Errorf("invalid cron step")
				}
			}
			low, high := bounds[i][0], bounds[i][1]
			if split[0] != "*" {
				edges := strings.Split(split[0], "-")
				if len(edges) > 2 {
					return nil, fmt.Errorf("invalid cron range")
				}
				var err error
				low, err = strconv.Atoi(edges[0])
				if err != nil {
					return nil, err
				}
				high = low
				if len(edges) == 2 {
					high, err = strconv.Atoi(edges[1])
					if err != nil {
						return nil, err
					}
				} else if len(split) == 2 {
					high = bounds[i][1]
				}
			}
			if low < bounds[i][0] || high > bounds[i][1] || high < low {
				return nil, fmt.Errorf("cron field out of range")
			}
			for v := low; v <= high; v += step {
				if i == 4 && v == 7 {
					f.values[0] = true
				} else {
					f.values[v] = true
				}
			}
		}
		result = append(result, f)
	}
	return result, nil
}

// NextCron uses standard five-field cron with lists, ranges and steps. Sunday is
// 0 or 7; restricted day-of-month and weekday combine with OR. IANA zones apply.
func NextCron(expression, zone string, after time.Time) (time.Time, error) {
	fields, err := parseCron(expression)
	if err != nil {
		return time.Time{}, err
	}
	if zone == "" {
		zone = "UTC"
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid schedule timezone")
	}
	candidate := after.Truncate(time.Minute).Add(time.Minute)
	end := candidate.AddDate(6, 0, 0)
	for candidate.Before(end) {
		local := candidate.In(location)
		day, weekday := fields[2].values[local.Day()], fields[4].values[int(local.Weekday())]
		matchesDay := day && weekday
		if !fields[2].wildcard && !fields[4].wildcard {
			matchesDay = day || weekday
		}
		if fields[0].values[local.Minute()] && fields[1].values[local.Hour()] && fields[3].values[int(local.Month())] && matchesDay {
			return candidate, nil
		}
		candidate = candidate.Add(time.Minute)
	}
	return time.Time{}, fmt.Errorf("cron has no occurrence within six years")
}
