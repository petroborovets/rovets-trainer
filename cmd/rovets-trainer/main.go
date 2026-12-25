// Command rovets-trainer plans cycling training from your Garmin data.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"golang.org/x/term"

	"rovets-trainer/internal/app"
	"rovets-trainer/internal/intervals"
	"rovets-trainer/internal/roundtrip"
	"rovets-trainer/internal/secrets"
)

const usage = `Rovets Trainer: cycling training plans from your Garmin data

Run it without a command to open the app in your browser. Everything in the app
can also be done here:

Usage: rovets-trainer <command>

  profile  show or set your weekly hours and riding days
             -hours 6-8  -days tue,thu,sat,sun  -long sun
  plan     show your training plan, or a preview if there is none yet
             -send              save it and add the next week to your intervals.icu calendar
             -new               plan again, except for weeks already sent
             -weeks 4           how many weeks to plan
  rules    show the training rules and the evidence behind them

  setup    save your intervals.icu API key in the system keychain
  check    show whether Garmin rides and health data are arriving
  send     put a 17-minute test workout on your intervals.icu calendar
             -date 2026-01-31   day to use, up to 6 days ahead (default: tomorrow)
             -indoor            mark it as an indoor ride
  status   show whether sent workouts reached Garmin and were ridden
  remove   delete the test workouts
  forget   delete the saved API key
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return openApp(ctx)
	}
	switch args[0] {
	case "serve":
		return serveCommand(ctx, args[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "setup":
		return setup(ctx)
	case "forget":
		if err := secrets.DeleteIntervalsKey(); err != nil {
			return err
		}
		fmt.Println("API key deleted.")
		return nil
	case "profile":
		return profileCommand(args[1:])
	case "plan":
		return planCommand(ctx, args[1:], time.Now())
	case "rules":
		rulesCommand()
		return nil
	case "check", "send", "status", "remove":
	default:
		return fmt.Errorf("unknown command %q, run \"rovets-trainer help\"", args[0])
	}

	now := time.Now()
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var date *string
	var indoor *bool
	if args[0] == "send" {
		date = fs.String("date", now.AddDate(0, 0, 1).Format(time.DateOnly), "day to use")
		indoor = fs.Bool("indoor", false, "mark it as an indoor ride")
	}
	if err := fs.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}

	key, err := secrets.IntervalsKey()
	if err != nil {
		return err
	}
	t := roundtrip.Test{API: intervals.New(key), Out: os.Stdout, Now: now}
	switch args[0] {
	case "check":
		return t.Check(ctx)
	case "send":
		d, err := parseDate(*date, now)
		if err != nil {
			return err
		}
		msg, err := t.Send(ctx, d, *indoor)
		if err != nil {
			return err
		}
		fmt.Println(msg)
		return nil
	case "status":
		return t.Status(ctx)
	default:
		n, err := t.Remove(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("Removed %d test workout(s).\n", n)
		return nil
	}
}

// parseDate accepts only days that intervals.icu will upload to Garmin soon.
func parseDate(s string, now time.Time) (time.Time, error) {
	d, err := time.ParseInLocation(time.DateOnly, s, now.Location())
	if err != nil {
		return d, fmt.Errorf("%q is not a date like 2026-01-31", s)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if d.Before(today) || d.After(today.AddDate(0, 0, 6)) {
		return d, errors.New("choose a day from today to 6 days ahead, because only the next week is uploaded to Garmin")
	}
	return d, nil
}

func setup(ctx context.Context) error {
	fmt.Println("In intervals.icu, open Settings > Developer Settings and copy your API key.")
	fmt.Print("Paste it here (it stays hidden): ")
	key, err := readSecret()
	fmt.Println()
	if err != nil {
		return err
	}
	a := app.App{SaveKey: secrets.SaveIntervalsKey, Client: intervals.New}
	if err := a.Connect(ctx, key); err != nil {
		return err
	}
	fmt.Println("The key works and is saved in your system keychain. Next: rovets-trainer check")
	return nil
}

func readSecret() (string, error) {
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		return strings.TrimSpace(string(b)), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if line = strings.TrimSpace(line); line != "" {
		return line, nil
	}
	return "", err
}
