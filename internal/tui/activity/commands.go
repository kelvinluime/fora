package activity

import (
	"sort"
	"time"

	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

// ActivityStats holds all computed analytics data. Stored directly on the
// screen model so adding new fields only requires touching this one struct.
type ActivityStats struct {
	Counts            map[string]int
	Durations         map[string]int // local date → total seconds
	CurrentStreak     int
	BestStreak        int
	TotalLastYear     int
	TotalSecsLastYear int
	// weekly digest
	LastWeekSessions     int
	LastWeekSeconds      int
	LastWeekBestDay      string
	LastWeekBestDayCount int
	LastWeekTopTask      string
	LastWeekTopTaskCount int
	PrevWeekSessions     int
	BestWeekSessions     int
	WeeklyGoal           int
	ThisWeekSessions     int // current calendar week (Mon→today)
	// intention closure
	IntentionCompletionRate float64 // fraction of "yes"+"partial" out of sessions with an outcome
}

// fetchActivityDataSync computes activity stats directly (no tea.Cmd
// indirection). It only reads local focus_sessions data (SQLite, fast, no
// network involved), so the screen calls it synchronously at construction
// time — before its first render — instead of dispatching it as an async
// command and showing an empty first frame.
func fetchActivityDataSync() (*ActivityStats, error) {
	now := time.Now()
	loc := now.Location()

	// Start of today in local time
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	// Fetch 52 weeks + buffer to cover any terminal width up to a full year
	startLocal := today.AddDate(0, 0, -(52*7 + 6))
	startUTC := startLocal.UTC().Format(time.RFC3339)

	rows, err := db.Query(`SELECT end_time, duration, COALESCE(intention_outcome, '') FROM focus_sessions WHERE end_time >= ? AND skipped = 0`, startUTC)
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int)
	durations := make(map[string]int)
	intentionOutcomeTotal := 0
	intentionOutcomePositive := 0

	for rows.Next() {
		var endTimeStr string
		var duration int
		var intentionOutcome string
		if err := rows.Scan(&endTimeStr, &duration, &intentionOutcome); err != nil {
			continue
		}
		t, err := time.Parse(time.RFC3339, endTimeStr)
		if err != nil {
			continue
		}
		localTime := t.In(loc)
		dateStr := localTime.Format("2006-01-02")
		counts[dateStr]++
		durations[dateStr] += duration
		if intentionOutcome != "" {
			intentionOutcomeTotal++
			if intentionOutcome == "yes" || intentionOutcome == "partial" {
				intentionOutcomePositive++
			}
		}
	}
	rows.Close() // close before next db call to avoid deadlock (maxOpenConns=1)

	var intentionCompletionRate float64
	if intentionOutcomeTotal > 0 {
		intentionCompletionRate = float64(intentionOutcomePositive) / float64(intentionOutcomeTotal)
	}

	// All-time best streak: needs a separate unfiltered query so it isn't
	// capped to the ~1 year window used for the heatmap.
	allTimeCounts := make(map[string]int)
	allRows, allErr := db.Query(`SELECT end_time FROM focus_sessions`)
	if allErr == nil {
		for allRows.Next() {
			var endTimeStr string
			if err := allRows.Scan(&endTimeStr); err != nil {
				continue
			}
			t, err := time.Parse(time.RFC3339, endTimeStr)
			if err != nil {
				continue
			}
			allTimeCounts[t.In(loc).Format("2006-01-02")]++
		}
		allRows.Close()
	}

	todayStr := today.Format("2006-01-02")
	currentStreak := calcCurrentStreak(counts, today, todayStr)
	bestStreak := calcBestStreak(allTimeCounts)

	// Aggregate sessions and focus time in the last 365 days
	yearAgoStr := today.AddDate(-1, 0, 0).Format("2006-01-02")
	totalLastYear := 0
	totalSecsLastYear := 0
	for dateStr, count := range counts {
		if dateStr >= yearAgoStr {
			totalLastYear += count
			totalSecsLastYear += durations[dateStr]
		}
	}

	// Weekly digest computation
	wd := int(today.Weekday())
	if wd == 0 {
		wd = 7
	}
	thisMonday := today.AddDate(0, 0, -(wd - 1))

	// Best week: find the Mon–Sun with the highest session count (last 90 days)
	bestWeekSessions := 0
	ninetyDaysAgo := today.AddDate(0, 0, -90)
	for mon := thisMonday; !mon.Before(ninetyDaysAgo); mon = mon.AddDate(0, 0, -7) {
		weekCount := 0
		for i := 0; i < 7; i++ {
			weekCount += counts[mon.AddDate(0, 0, i).Format("2006-01-02")]
		}
		if weekCount > bestWeekSessions {
			bestWeekSessions = weekCount
		}
	}
	// Current calendar week (Mon → today)
	thisWeekSessions := 0
	for d := thisMonday; !d.After(today); d = d.AddDate(0, 0, 1) {
		thisWeekSessions += counts[d.Format("2006-01-02")]
	}

	// Last 7 days: rolling window today-6 → today
	last7Start := today.AddDate(0, 0, -6)
	prev7Start := today.AddDate(0, 0, -13)

	last7Sessions := 0
	last7Seconds := 0
	last7BestDay := ""
	last7BestDayCount := 0
	for i := 0; i < 7; i++ {
		d := last7Start.AddDate(0, 0, i)
		ds := d.Format("2006-01-02")
		c := counts[ds]
		last7Sessions += c
		last7Seconds += durations[ds]
		if c > last7BestDayCount {
			last7BestDayCount = c
			last7BestDay = d.Format("Jan 2")
		}
	}

	// Prior 7 days: for comparison delta
	prev7Sessions := 0
	for i := 0; i < 7; i++ {
		d := prev7Start.AddDate(0, 0, i)
		prev7Sessions += counts[d.Format("2006-01-02")]
	}

	// Top task last 7 days query
	last7StartUTC := last7Start.UTC().Format(time.RFC3339)
	tomorrowUTC := today.AddDate(0, 0, 1).UTC().Format(time.RFC3339)

	var lastWeekTopTask string
	var lastWeekTopTaskCount int

	taskRows, taskErr := db.Query(`
			SELECT card_name, COUNT(*) as cnt FROM focus_sessions
			WHERE end_time >= ? AND end_time < ?
			GROUP BY card_name ORDER BY cnt DESC LIMIT 1
		`, last7StartUTC, tomorrowUTC)
	if taskErr == nil {
		if taskRows.Next() {
			taskRows.Scan(&lastWeekTopTask, &lastWeekTopTaskCount)
		}
		taskRows.Close() // explicit close — main rows cursor still open via defer
	}

	weeklyGoal, _ := config.GetWeeklyGoal()

	return &ActivityStats{
		Counts:                  counts,
		Durations:               durations,
		CurrentStreak:           currentStreak,
		BestStreak:              bestStreak,
		TotalLastYear:           totalLastYear,
		TotalSecsLastYear:       totalSecsLastYear,
		LastWeekSessions:        last7Sessions,
		LastWeekSeconds:         last7Seconds,
		LastWeekBestDay:         last7BestDay,
		LastWeekBestDayCount:    last7BestDayCount,
		LastWeekTopTask:         lastWeekTopTask,
		LastWeekTopTaskCount:    lastWeekTopTaskCount,
		PrevWeekSessions:        prev7Sessions,
		BestWeekSessions:        bestWeekSessions,
		WeeklyGoal:              weeklyGoal,
		ThisWeekSessions:        thisWeekSessions,
		IntentionCompletionRate: intentionCompletionRate,
	}, nil
}

func calcCurrentStreak(counts map[string]int, today time.Time, todayStr string) int {
	// If today has no sessions, allow starting from yesterday (day just started)
	cursor := today
	if counts[todayStr] == 0 {
		cursor = today.AddDate(0, 0, -1)
	}

	streak := 0
	for {
		dateStr := cursor.Format("2006-01-02")
		if counts[dateStr] == 0 {
			break
		}
		streak++
		cursor = cursor.AddDate(0, 0, -1)
	}
	return streak
}

func calcBestStreak(counts map[string]int) int {
	// Build sorted slice of dates that have ≥ 1 session
	var days []string
	for d, c := range counts {
		if c > 0 {
			days = append(days, d)
		}
	}
	sort.Strings(days)

	if len(days) == 0 {
		return 0
	}

	best := 1
	current := 1
	for i := 1; i < len(days); i++ {
		prev, _ := time.Parse("2006-01-02", days[i-1])
		curr, _ := time.Parse("2006-01-02", days[i])
		if curr.Sub(prev) == 24*time.Hour {
			current++
			if current > best {
				best = current
			}
		} else {
			current = 1
		}
	}
	return best
}
