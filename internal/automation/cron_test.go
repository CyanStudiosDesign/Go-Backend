package automation

import (
	"testing"
	"time"
)

func TestCronSchedule(t *testing.T) {
	start := time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC)
	next, err := NextCron("0 9 * * 1-5", "Asia/Kolkata", start)
	want := time.Date(2026, 12, 14, 3, 30, 0, 0, time.UTC)
	if err != nil || !next.Equal(want) {
		t.Fatalf("%v %v", next, err)
	}
	next, err = NextCron("*/15 * * * *", "UTC", time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC))
	if err != nil || next.Minute() != 15 {
		t.Fatal(next, err)
	}
	for _, s := range []string{"* * *", "60 * * * *", "*/0 * * * *", "1-0 * * * *"} {
		if _, err = NextCron(s, "UTC", start); err == nil {
			t.Fatal("accepted", s)
		}
	}
}
