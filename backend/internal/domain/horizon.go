package domain

import "time"

// DefaultAllowedHorizons are the prediction horizons (in days) the ML service has a dedicated model for.
var DefaultAllowedHorizons = []int{7, 14, 30, 60}

// DateOnly truncates a timestamp to midnight UTC (all dates in the system are UTC calendar days).
func DateOnly(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DaysUntil returns the number of whole calendar days from today to the departure date.
// It is negative for flights that already left and 0 for a flight leaving today.
func DaysUntil(depart, today time.Time) int {
	return int(DateOnly(depart).Sub(DateOnly(today)).Hours() / 24)
}

// EffectiveHorizon is the real length of the observation window: it never extends past the departure
// date ("early stopping"). A 60-day request for a flight leaving in 31 days is observed for 31 days only.
func EffectiveHorizon(requestedDays, daysToDeparture int) int {
	if daysToDeparture < requestedDays {
		return daysToDeparture
	}
	return requestedDays
}
