package srs

import (
	"fmt"
	"math"
	"time"
)

const (
	RatingAgain = 1
	RatingHard  = 2
	RatingGood  = 3
	RatingEasy  = 4
)

// ReviewXP is the XP for reviewing a due card. It is paid once per card per day: a card rated
// "Again" comes back in 10 minutes, but the repeat review earns nothing.
const ReviewXP = 5

// NoReviewXPNoteUz explains a review that earned no XP.
const NoReviewXPNoteUz = "Takrorlandi. Bu so‘z uchun bugungi XP allaqachon olingan."

// CardState represents SM-2 scheduling parameters for one flashcard.
type CardState struct {
	Repetitions  int
	IntervalDays int
	EaseFactor   float64
	Lapses       int
	NextReviewAt time.Time
}

// Review computes the next SM-2 scheduling state for the given rating (1..4) at time now.
func Review(state CardState, rating int, now time.Time) CardState {
	ef := state.EaseFactor
	if ef <= 0 {
		ef = 2.5
	}
	if ef < 1.3 {
		ef = 1.3
	}

	out := CardState{
		Repetitions:  state.Repetitions,
		IntervalDays: state.IntervalDays,
		EaseFactor:   ef,
		Lapses:       state.Lapses,
	}

	switch rating {
	case RatingAgain:
		out.Repetitions = 0
		out.IntervalDays = 0
		out.Lapses++
		out.EaseFactor = math.Max(1.3, ef-0.2)
		out.NextReviewAt = now.Add(10 * time.Minute)
	case RatingHard:
		if out.Repetitions == 0 {
			out.IntervalDays = 1
		} else {
			out.IntervalDays = maxInt(1, int(math.Round(float64(out.IntervalDays)*1.2)))
		}
		out.Repetitions++
		out.EaseFactor = math.Max(1.3, ef-0.15)
		out.NextReviewAt = now.Add(time.Duration(out.IntervalDays) * 24 * time.Hour)
	case RatingEasy:
		if out.Repetitions == 0 {
			out.IntervalDays = 4
		} else {
			out.IntervalDays = maxInt(out.IntervalDays+1, int(math.Round(float64(out.IntervalDays)*ef*1.3)))
		}
		out.Repetitions++
		out.EaseFactor = ef + 0.15
		out.NextReviewAt = now.Add(time.Duration(out.IntervalDays) * 24 * time.Hour)
	default: // RatingGood
		switch out.Repetitions {
		case 0:
			out.IntervalDays = 1
		case 1:
			out.IntervalDays = 6
		default:
			out.IntervalDays = maxInt(1, int(math.Round(float64(out.IntervalDays)*ef)))
		}
		out.Repetitions++
		out.NextReviewAt = now.Add(time.Duration(out.IntervalDays) * 24 * time.Hour)
	}

	out.EaseFactor = math.Round(out.EaseFactor*100) / 100
	return out
}

// FormatIntervalUz returns a compact Uzbek interval hint for a button (e.g., "10 daq", "1 kun", "6 kun").
func FormatIntervalUz(rating int, state CardState, now time.Time) string {
	next := Review(state, rating, now)
	if next.IntervalDays == 0 {
		mins := int(math.Round(next.NextReviewAt.Sub(now).Minutes()))
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("%d daq", mins)
	}
	if next.IntervalDays >= 30 {
		months := next.IntervalDays / 30
		if months == 1 {
			return "1 oy"
		}
		return fmt.Sprintf("%d oy", months)
	}
	return fmt.Sprintf("%d kun", next.IntervalDays)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
