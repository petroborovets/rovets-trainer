package plan

import (
	"time"

	"rovets-trainer/internal/workout"
)

// Basis says how well a rule is supported, so that habits of the sport are
// never presented as science.
type Basis string

const (
	Study    Basis = "study"
	Practice Basis = "coaching practice"
)

// Rule is one training principle the planner follows.
type Rule struct {
	Text   string
	Basis  Basis
	Source string
}

// Rules lists every principle built into the planner. Review them when new
// research appears, and change the numbers below to match.
var Rules = []Rule{
	{"Two hard sessions a week, the rest easy.", Study,
		"Seiler 2013, 35 recreational cyclists, about 6 h/week. https://pubmed.ncbi.nlm.nih.gov/21812820/"},
	{"Build the main interval session towards 4 x 8 minutes. It beat 4 x 4 and 4 x 16 in that study. The study set intensity by effort, so our power targets are estimates.", Study,
		"Seiler 2013. https://pubmed.ncbi.nlm.nih.gov/21812820/"},
	{"Use work intervals of at least 2 minutes to spend more time near VO2max.", Study,
		"2026 meta-analysis of 239 interval protocols. https://pubmed.ncbi.nlm.nih.gov/42237396/"},
	{"Mix some threshold and tempo with mostly easy riding. No split between intensities was clearly best overall, but recreational athletes may gain more from this one.", Study,
		"2025 meta-analysis, 348 athletes, subgroup result. https://pubmed.ncbi.nlm.nih.gov/39888556/"},
	{"Before your event, train 41-60% less in total, but keep the hard sessions and the number of rides. We do this in two steps, over the last two weeks.", Study,
		"2023 meta-analysis of 14 studies of endurance athletes. https://pubmed.ncbi.nlm.nih.gov/37163550/"},
	{"In the 8 weeks before the taper of an event of 2.5 hours or more, give more of the week to the long ride.", Practice, "Practise what the event asks of you."},
	{"Every fourth week is easier.", Practice, "No good endurance trials found."},
	{"Start at most 15% above your recent weekly load, then add at most 10% a week.", Practice, "Common guidance, exact limits are a judgement."},
	{"Never put hard sessions on consecutive days, and keep them away from the long ride where possible.", Practice, ""},
	{"Keep at least one day a week without riding.", Practice, ""},
	{"When your 7-day average HRV is below your normal range, ride easy instead of hard. In studies this worked about as well as a fixed plan, sometimes slightly better. The exact range is our choice.", Study,
		"Javaloyes 2019, 17 well-trained cyclists, https://pubmed.ncbi.nlm.nih.gov/29809080/ and a meta-analysis, https://pubmed.ncbi.nlm.nih.gov/34489178/"},
	{"Ride easy when both resting heart rate and sleep are off. Take an easier week when HRV stays low for two weeks.", Practice, ""},
	{"Take away one interval when two of your last three rated rides felt much harder than planned. Add one when they felt much easier and you are well recovered.", Practice, ""},
}

const (
	maxRidesPerWeek   = 6
	weeksPerBlock     = 4 // the last one is the recovery week
	firstWeekIncrease = 1.15
	weeklyIncrease    = 1.10
	hardSessionLength = 70 * time.Minute
	shortestRide      = 40 * time.Minute
	minutesPerRide    = 50 // fewer hours than this per ride means fewer rides
	shortestTaperRide = 30 * time.Minute
	taperVolume       = 0.58 // of the usual week
	eventVolume       = 0.45 // without the event itself
	specificLongRide  = 2.75 // share of the easy time, normally 2
	warmup            = 12 * time.Minute
	cooldown          = 8 * time.Minute
)

// volume is each week's share of the usual weekly hours within a block.
var volume = [weeksPerBlock]float64{0.93, 1.00, 1.07, 0.60}

// set is the main part of a hard session.
type set struct {
	repeat     int
	work, rest time.Duration
	target     workout.Target
}

const minute = time.Minute

// Each list goes from easiest to hardest. One step up adds work time.
var (
	vo2maxLevels = []set{
		{4, 4 * minute, 3 * minute, workout.Target{Low: 107, High: 111}},
		{4, 5 * minute, 3 * minute, workout.Target{Low: 106, High: 110}},
		{4, 6 * minute, 3 * minute, workout.Target{Low: 105, High: 109}},
		{4, 7 * minute, 3 * minute, workout.Target{Low: 104, High: 108}},
		{4, 8 * minute, 3 * minute, workout.Target{Low: 103, High: 107}},
	}
	thresholdLevels = []set{
		{3, 8 * minute, 4 * minute, workout.Target{Low: 95, High: 99}},
		{3, 10 * minute, 4 * minute, workout.Target{Low: 95, High: 99}},
		{3, 12 * minute, 4 * minute, workout.Target{Low: 95, High: 99}},
		{2, 20 * minute, 5 * minute, workout.Target{Low: 93, High: 97}},
		{3, 15 * minute, 5 * minute, workout.Target{Low: 93, High: 97}},
	}
	tempoLevels = []set{
		{2, 12 * minute, 5 * minute, workout.Target{Low: 78, High: 85}},
		{2, 15 * minute, 5 * minute, workout.Target{Low: 78, High: 85}},
		{2, 20 * minute, 5 * minute, workout.Target{Low: 78, High: 85}},
	}
	enduranceTarget = workout.Target{Low: 60, High: 70}
	easyTarget      = workout.Target{Low: 50, High: 55}
)
