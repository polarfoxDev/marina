package helpers

import (
	"fmt"

	"github.com/robfig/cron/v3"
)

// CronParser parses the standard five-field cron expressions Marina accepts
// (minute hour day-of-month month day-of-week). The runner schedules with the
// same parser, so a schedule that validates is one that will run.
var CronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func ValidateCron(c string) error {
	if _, err := CronParser.Parse(c); err != nil {
		return fmt.Errorf("invalid cron expression %q (expected 5 fields: minute hour day-of-month month day-of-week): %w", c, err)
	}
	return nil
}
