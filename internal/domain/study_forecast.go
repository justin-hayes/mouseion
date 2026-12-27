package domain

import "time"

// StudyForecast is the number of recognition reviews forecast for the next
// Study day: the words in study, other than those introduced and not yet
// answered, whose review is due on the next Study day or earlier. It applies
// the rule Today uses (a review is due on the Study day containing its due
// time), so what is counted here is what Today then shows. A held or
// re-introducing word gets no reviews, so it is not counted. A word repeating
// today counts, since it becomes a review the next day.
func StudyForecast(progress []StudyProgress, now time.Time) int {
	end := NextStudyDayStart(NextStudyDayStart(now))
	count := 0
	for _, item := range progress {
		if item.Withdrawn || item.Held || item.Reintroducing || item.Memory.State == StudyStateNew {
			continue
		}
		if StudyReviewDue(item).Before(end) {
			count++
		}
	}
	return count
}

// StudyProductionForecast is the number of Production reviews forecast for the
// next Study day: the words that currently practise production (ADR 0192 §3)
// and whose Production progress StudyProductionReviewDue admits at the start of
// the next Study day, tomorrowStart. Overdue work still outstanding counts,
// words without Production progress (first attempts) do not, and a Paused
// language has no Production reviews. forms and table supply the current
// corpus frequency for the band rule; choices supplies the learner's choices.
func StudyProductionForecast(progress []StudyProgress, production []ProductionProgress, choices map[StudyItem]StudyProductionChoice, forms map[StudyItem][]string, table StudyFrequencyTable, status StudyStatus, now time.Time) int {
	if status == StudyStatusPaused {
		return 0
	}
	dueByProgress := studyProductionDueByProgress(progress, production, now)
	count := 0
	for _, word := range progress {
		eligibility := StudyProductionEligibility{
			FrequencyMass: StudyFrequencyTotal(word.StudyItem, forms[word.StudyItem], table),
			Choice:        choices[word.StudyItem],
		}
		if !StudyProductionEligible(word, eligibility) {
			continue
		}
		if _, due := dueByProgress[word.ID]; due {
			count++
		}
	}
	return count
}

// StudyForecastFormsNeeded returns the Study items whose Corpus forms the
// forecast needs, in progress order: none while the language is Paused;
// otherwise each word whose Production progress StudyProductionReviewDue admits
// at the start of the next Study day, that has no Production choice
// (ADR 0192 §3), and that meets the other Production eligibility conditions.
// The word is asked with an include choice so eligibility ignores frequency;
// the caller reads the forms to decide the band. A word with an include choice
// needs no forms, and an exclude choice never practises production.
func StudyForecastFormsNeeded(progress []StudyProgress, production []ProductionProgress, choices map[StudyItem]StudyProductionChoice, status StudyStatus, now time.Time) []StudyItem {
	if status == StudyStatusPaused {
		return nil
	}
	dueByProgress := studyProductionDueByProgress(progress, production, now)
	var needed []StudyItem
	for _, word := range progress {
		if choices[word.StudyItem] != "" {
			continue
		}
		if !StudyProductionEligible(word, StudyProductionEligibility{Choice: StudyProductionInclude}) {
			continue
		}
		if _, due := dueByProgress[word.ID]; !due {
			continue
		}
		needed = append(needed, word.StudyItem)
	}
	return needed
}

// studyProductionDueByProgress maps each word's ID to its Production progress
// when StudyProductionReviewDue admits that progress at the start of the next
// Study day. Words without Production progress and progress not yet due are
// absent.
func studyProductionDueByProgress(progress []StudyProgress, production []ProductionProgress, now time.Time) map[string]ProductionProgress {
	tomorrowStart := NextStudyDayStart(now)
	productionByProgress := make(map[string]ProductionProgress, len(production))
	for _, item := range production {
		productionByProgress[item.ProgressID] = item
	}
	dueByProgress := make(map[string]ProductionProgress, len(progress))
	for _, word := range progress {
		item, ok := productionByProgress[word.ID]
		if !ok {
			continue
		}
		if _, due := StudyProductionReviewDue(item, tomorrowStart); due {
			dueByProgress[word.ID] = item
		}
	}
	return dueByProgress
}

// StudyTomorrowReviewForecast is tomorrow's forecast line count: recognition
// reviews plus Production reviews due on the next Study day (ADR 0193 §9).
func StudyTomorrowReviewForecast(progress []StudyProgress, production []ProductionProgress, choices map[StudyItem]StudyProductionChoice, forms map[StudyItem][]string, table StudyFrequencyTable, status StudyStatus, now time.Time) int {
	return StudyForecast(progress, now) +
		StudyProductionForecast(progress, production, choices, forms, table, status, now)
}
