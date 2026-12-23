package api

import (
	"math"
	"sort"
	"time"

	"github.com/javiermm8/open-gym-vault/internal/api/gen"
	"github.com/javiermm8/open-gym-vault/internal/db"
	"github.com/oapi-codegen/runtime/types"
)

// maxActivityPeriods limits how many weeks or months a single request can return, since the empty ones are included.
const maxActivityPeriods = 1200

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// average returns nil if there's nothing to average.
func average(sum float64, count int64) *float64 {
	if count == 0 {
		return nil
	}
	v := round2(sum / float64(count))
	return &v
}

// estimated1RM uses the Epley formula. It gets less accurate the more reps there are.
func estimated1RM(weight float64, reps int32) float64 {
	if reps == 1 {
		return weight
	}
	return round2(weight * (1 + float64(reps)/30))
}

// progressPoints summarizes each session. Sets must be from a single exercise and sorted by session.
func progressPoints(sets []db.ListSetsRow) []gen.ExerciseProgressPoint {
	points := make([]gen.ExerciseProgressPoint, 0)
	for i, set := range sets {
		if i == 0 || set.SessionID != sets[i-1].SessionID {
			points = append(points, gen.ExerciseProgressPoint{
				SessionId:     set.SessionID,
				Date:          set.StartTime.Time,
				TopWeight:     set.Weight,
				TopWeightReps: int(set.Reps),
				Estimated1rm:  estimated1RM(set.Weight, set.Reps),
			})
		}
		p := &points[len(points)-1]
		if set.Weight > p.TopWeight || set.Weight == p.TopWeight && int(set.Reps) > p.TopWeightReps {
			p.TopWeight = set.Weight
			p.TopWeightReps = int(set.Reps)
		}
		p.Estimated1rm = max(p.Estimated1rm, estimated1RM(set.Weight, set.Reps))
		p.Volume = round2(p.Volume + set.Weight*float64(set.Reps))
		p.TotalReps += int(set.Reps)
		p.Sets++
	}
	return points
}

// exerciseRecords finds the records of an exercise. Ties go to whoever came first, that's when the record was set.
func exerciseRecords(sets []db.ListSetsRow) gen.ExerciseRecordsResponse {
	records := gen.ExerciseRecordsResponse{MostRepsByWeight: make([]gen.SetRecord, 0)}
	byWeight := make(map[float64]gen.SetRecord)

	for _, set := range sets {
		record := gen.SetRecord{
			SessionId:    set.SessionID,
			Date:         set.StartTime.Time,
			Weight:       set.Weight,
			Reps:         int(set.Reps),
			Estimated1rm: estimated1RM(set.Weight, set.Reps),
		}
		if best := records.HeaviestWeight; best == nil || record.Weight > best.Weight ||
			record.Weight == best.Weight && record.Reps > best.Reps {
			records.HeaviestWeight = &record
		}
		if best := records.BestEstimated1rm; best == nil || record.Estimated1rm > best.Estimated1rm {
			records.BestEstimated1rm = &record
		}
		if best, ok := byWeight[record.Weight]; !ok || record.Reps > best.Reps {
			byWeight[record.Weight] = record
		}
	}

	for _, p := range progressPoints(sets) {
		if best := records.BestSessionVolume; best == nil || p.Volume > best.Volume {
			records.BestSessionVolume = &gen.VolumeRecord{SessionId: p.SessionId, Date: p.Date, Volume: p.Volume}
		}
	}

	for _, r := range byWeight {
		records.MostRepsByWeight = append(records.MostRepsByWeight, r)
	}
	sort.Slice(records.MostRepsByWeight, func(i, j int) bool {
		return records.MostRepsByWeight[i].Weight > records.MostRepsByWeight[j].Weight
	})
	return records
}

// plateaus returns the exercises that haven't improved in at least minSessions sessions. Sets must be sorted by
// exercise and then by session. Without added weight there's no 1RM to compare, so reps count instead.
func plateaus(sets []db.ListSetsRow, minSessions int) []gen.Plateau {
	out := make([]gen.Plateau, 0)
	for start := 0; start < len(sets); {
		end := start
		for end < len(sets) && sets[end].ExerciseID == sets[start].ExerciseID {
			end++
		}

		points := progressPoints(sets[start:end])
		best := 0
		for i, p := range points {
			b := points[best]
			if p.Estimated1rm > b.Estimated1rm ||
				p.Estimated1rm == 0 && b.Estimated1rm == 0 && p.TopWeightReps > b.TopWeightReps {
				best = i
			}
		}

		if since := len(points) - 1 - best; since >= minSessions {
			out = append(out, gen.Plateau{
				ExerciseId:        sets[start].ExerciseID,
				ExerciseName:      sets[start].ExerciseName,
				BestEstimated1rm:  points[best].Estimated1rm,
				BestDate:          points[best].Date,
				LastPerformed:     points[len(points)-1].Date,
				SessionsSinceBest: since,
			})
		}
		start = end
	}
	return out
}

func overview(sessions []db.ListSessionStatsRow) gen.OverviewStatsResponse {
	var out gen.OverviewStatsResponse
	var effort float64
	var effortCount int64
	for _, s := range sessions {
		out.Sessions++
		out.TotalTimeSeconds += int(s.TotalSeconds)
		out.Volume += s.Volume
		out.Sets += int(s.Sets)
		out.Reps += int(s.Reps)
		if s.OverallPerceivedEffort.Valid {
			effort += float64(s.OverallPerceivedEffort.Int32)
			effortCount++
		}
	}
	out.Volume = round2(out.Volume)
	out.AverageSessionSeconds = average(float64(out.TotalTimeSeconds), int64(out.Sessions))
	out.AveragePerceivedEffort = average(effort, effortCount)
	return out
}

// weekStart returns the Monday of t's week in loc. The result is a plain date at midnight UTC, so adding days to it
// isn't affected by daylight saving time.
func weekStart(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	sinceMonday := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-sinceMonday, 0, 0, 0, 0, time.UTC)
}

func monthStart(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// activityPeriods groups sessions, sorted by date, by week or month. Periods without sessions between the first and
// the last one are included. Reports false if there are more than maxActivityPeriods.
func activityPeriods(sessions []db.ListSessionStatsRow, monthly bool, loc *time.Location) ([]gen.ActivityPeriod, bool) {
	periodStart := weekStart
	next := func(t time.Time) time.Time { return t.AddDate(0, 0, 7) }
	if monthly {
		periodStart = monthStart
		next = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
	}

	periods := make([]gen.ActivityPeriod, 0)
	for _, s := range sessions {
		start := periodStart(s.StartTime.Time, loc)
		if len(periods) == 0 {
			periods = append(periods, gen.ActivityPeriod{PeriodStart: types.Date{Time: start}})
		}
		for last := periods[len(periods)-1].PeriodStart.Time; last.Before(start); {
			if len(periods) == maxActivityPeriods {
				return nil, false
			}
			last = next(last)
			periods = append(periods, gen.ActivityPeriod{PeriodStart: types.Date{Time: last}})
		}
		p := &periods[len(periods)-1]
		p.Sessions++
		p.TotalTimeSeconds += int(s.TotalSeconds)
		p.Volume = round2(p.Volume + s.Volume)
	}
	return periods, true
}

// consistency calculates weekly streaks. Sessions must be sorted by date, the ones after now are ignored.
func consistency(sessions []db.ListSessionStatsRow, now time.Time, loc *time.Location) gen.ConsistencyStatsResponse {
	var out gen.ConsistencyStatsResponse
	thisWeek := weekStart(now, loc)

	var first, last time.Time
	count, streak := 0, 0
	for _, s := range sessions {
		if s.StartTime.Time.After(now) {
			break
		}
		week := weekStart(s.StartTime.Time, loc)
		switch {
		case count == 0:
			first = week
			streak = 1
		case week.Equal(last):
		case week.Equal(last.AddDate(0, 0, 7)):
			streak++
		default:
			streak = 1
		}
		last = week
		count++
		out.LongestStreakWeeks = max(out.LongestStreakWeeks, streak)
	}
	if count == 0 {
		return out
	}

	// This week isn't over, so not having trained yet doesn't break the streak
	if !last.Before(thisWeek.AddDate(0, 0, -7)) {
		out.CurrentStreakWeeks = streak
	}
	// Unix seconds instead of Sub, which overflows after 292 years
	weeks := (thisWeek.Unix()-first.Unix())/(7*24*60*60) + 1
	out.AverageSessionsPerWeek = round2(float64(count) / float64(weeks))
	return out
}
