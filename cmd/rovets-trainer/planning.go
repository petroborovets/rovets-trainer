package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"rovets-trainer/internal/app"
	"rovets-trainer/internal/config"
	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/plan"
	"rovets-trainer/internal/store"
	"rovets-trainer/internal/workout"
)

func profileCommand(args []string) error {
	path, err := config.ProfilePath()
	if err != nil {
		return err
	}
	p, err := config.LoadProfile(path)
	if errors.Is(err, config.ErrNoProfile) {
		p = plan.Profile{Goal: plan.GoalFTP}
		if len(args) == 0 {
			return err
		}
	} else if err != nil && len(args) == 0 {
		return err
	}

	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	hours := fs.String("hours", "", "weekly hours, for example 6-8")
	days := fs.String("days", "", "riding days, for example tue,thu,sat,sun")
	long := fs.String("long", "", "day of the long ride")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if *hours != "" {
		if n, _ := fmt.Sscanf(*hours, "%g-%g", &p.MinHours, &p.MaxHours); n != 2 {
			return fmt.Errorf("%q is not a range like 6-8", *hours)
		}
	}
	if *days != "" {
		p.Days = nil
		for _, s := range strings.Split(*days, ",") {
			d, err := plan.ParseDay(s)
			if err != nil {
				return err
			}
			p.Days = append(p.Days, d)
		}
	}
	if *long != "" {
		if p.LongDay, err = plan.ParseDay(*long); err != nil {
			return err
		}
	}
	if len(args) > 0 {
		if err := config.SaveProfile(path, p); err != nil {
			return err
		}
	}
	fmt.Printf("Goal:       raise FTP\nHours:      %g-%g a week\nDays:       %v\nLong ride:  %v\nSaved in:   %s\n", p.MinHours, p.MaxHours, p.Days, p.LongDay, path)
	return nil
}

func planCommand(ctx context.Context, args []string, now time.Time) error {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	weeks := fs.Int("weeks", 4, "how many weeks to plan")
	fresh := fs.Bool("new", false, "plan again, except for weeks already sent")
	sendIt := fs.Bool("send", false, "save the plan and send its next week to your intervals.icu calendar")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	a, err := app.Open()
	if err != nil {
		return err
	}
	defer a.Store.Close()
	a.Now = func() time.Time { return now }
	api, err := a.API()
	if err != nil {
		return err
	}
	saved, err := a.Saved()
	if err != nil {
		return err
	}

	if len(saved) == 0 || *fresh {
		built, err := a.NewPlan(ctx, *weeks)
		if err != nil {
			return err
		}
		if !*sendIt {
			return showPreview(ctx, api, built)
		}
		if err := a.Use(built); err != nil {
			return err
		}
	}
	if *sendIt {
		results, err := a.SendNextWeek(ctx)
		for _, r := range results {
			line := fmt.Sprintf("%s  %-14s %s", r.Date.Format("Mon 02 Jan"), r.Outcome, r.Name)
			if r.Reason != "" {
				line += ", because " + r.Reason
			}
			fmt.Println(line)
		}
		return err
	}
	athlete, err := api.Athlete(ctx)
	if err != nil {
		return err
	}
	printSaved(os.Stdout, saved, athlete.CyclingFTP())
	return nil
}

func showPreview(ctx context.Context, api *intervals.Client, weeks []plan.Week) error {
	athlete, err := api.Athlete(ctx)
	if err != nil {
		return err
	}
	fmt.Println("Preview only: nothing is saved or on your intervals.icu calendar. Add -send to use this plan.")
	for _, w := range weeks {
		printWeek(os.Stdout, w, athlete.CyclingFTP(), nil)
	}
	return nil
}

func printSaved(out io.Writer, saved []store.Session, ftp int) {
	fmt.Fprintln(out, "Your saved plan. Changes you make on your intervals.icu calendar are kept, but not shown here yet.")
	var w plan.Week
	var states []store.State
	for i, s := range saved {
		w.Start, w.Recovery = s.WeekStart, s.Recovery
		w.Sessions, states = append(w.Sessions, s.Session), append(states, s.State)
		if i == len(saved)-1 || !saved[i+1].WeekStart.Equal(s.WeekStart) {
			printWeek(out, w, ftp, states)
			w, states = plan.Week{}, nil
		}
	}
}

func rulesCommand() {
	for i, r := range plan.Rules {
		fmt.Printf("%d. %s\n   Based on: %s. %s\n", i+1, r.Text, r.Basis, r.Source)
	}
}

func printWeek(out io.Writer, w plan.Week, ftp int, states []store.State) {
	label := ""
	if w.Recovery {
		label = ", recovery week"
	}
	fmt.Fprintf(out, "\nWeek from %s: %s, load about %.0f%s\n", w.Start.Format("2 January"), hm(w.Duration()), w.Load(), label)
	for i, s := range w.Sessions {
		state := ""
		if states != nil {
			state = fmt.Sprintf("%-8s", states[i])
		}
		fmt.Fprintf(out, "  %s  %s%-10s %-7s %s\n", s.Date.Format("Mon 02 Jan"), state, s.Kind, hm(s.Workout.Duration()), mainSet(s.Workout, ftp))
	}
}

func hm(d time.Duration) string { return fmt.Sprintf("%dh%02d", int(d.Hours()), int(d.Minutes())%60) }

// mainSet describes the part of a workout that matters most.
func mainSet(w workout.Workout, ftp int) string {
	for _, b := range w.Blocks {
		s := b.Steps[0]
		watts := fmt.Sprintf("%d-%d%% (%d-%d W)", s.Target.Low, s.Target.High, percent(ftp, s.Target.Low), percent(ftp, s.Target.High))
		if b.Repeat > 1 && len(b.Steps) == 2 {
			return fmt.Sprintf("%d x %d min at %s, %d min easy between", b.Repeat, s.Duration/time.Minute, watts, b.Steps[1].Duration/time.Minute)
		}
		if len(w.Blocks) == 1 {
			return "steady at " + watts
		}
	}
	return w.Name
}

func percent(ftp, p int) int { return (ftp*p + 50) / 100 }
