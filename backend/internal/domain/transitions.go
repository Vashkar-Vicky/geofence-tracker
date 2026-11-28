package domain

import "sort"

// Transitions compares the geofences a vehicle was inside before an update
// with the ones it is inside now and returns the IDs it entered and exited,
// each sorted for deterministic output.
func Transitions(previous, current []string) (entered, exited []string) {
	prev := make(map[string]struct{}, len(previous))
	for _, id := range previous {
		prev[id] = struct{}{}
	}
	curr := make(map[string]struct{}, len(current))
	for _, id := range current {
		curr[id] = struct{}{}
		if _, ok := prev[id]; !ok {
			entered = append(entered, id)
		}
	}
	for id := range prev {
		if _, ok := curr[id]; !ok {
			exited = append(exited, id)
		}
	}
	sort.Strings(entered)
	sort.Strings(exited)
	return entered, exited
}

// ShouldAlert decides whether a geofence event is pushed to real-time
// clients. It returns the IDs of the matching rules and whether to alert.
//
// An event alerts when at least one active rule matches it. Entering or
// leaving a restricted zone always alerts when alwaysAlertRestricted is set,
// even without a rule, so a forgotten rule never hides a breach.
func ShouldAlert(rules []AlertRule, ev GeofenceEvent, alwaysAlertRestricted bool) ([]string, bool) {
	var matched []string
	for _, r := range rules {
		if r.Matches(ev.GeofenceID, ev.VehicleID, ev.EventType) {
			matched = append(matched, r.ID)
		}
	}
	if len(matched) > 0 {
		return matched, true
	}
	return nil, alwaysAlertRestricted && ev.Category == CategoryRestricted
}
