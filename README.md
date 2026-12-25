# Rovets Trainer

Cycling training plans from your Garmin data. Runs on your own computer (Mac,
Windows or Linux), with your own accounts.

**Status:** early. It makes a training plan, sends it to your Garmin a week
at a time, and suggests changes from your health data and effort ratings.

## Use it

Open the app: on a Mac, double-click "Rovets Trainer". On Windows and Linux, run
`rovets-trainer`. It opens in your browser, but runs only on your computer and
can't be reached from anywhere else.

1. **Connect.** Create a free account at https://intervals.icu and connect Garmin
   in its Settings. Turn on activity download, wellness download and "Upload
   planned workouts", and set your cycling FTP. Then paste your API key into the
   app. It is kept in the system keychain.
2. **Describe your week:** hours, riding days, the day of the long ride, and a
   target event if you have one.
3. **Look at the plan.** It is only on your computer, and you can change or clear
   it at any time.
4. **Send a week to Garmin.** Each week can be sent from seven days before it
   starts. After that your changes on the intervals.icu calendar are never
   overwritten, and a day where you already have your own workout is left alone.

Click a workout to move it within its week, change its steps, turn it into an
easy ride, or remove it. If it was already sent, your intervals.icu calendar
changes too.

The Today box compares your HRV, resting heart rate and sleep with your own
normal, and looks at how hard your last rides felt. It suggests changes, and
nothing changes until you press the button.

The Connection page shows whether rides and health data arrive, and can add a
17-minute test workout. The Rules page lists the training rules and says which
come from studies and which are only coaching practice. This is not medical
advice.

The pages follow your computer's light or dark setting. The sun and moon switch
at the top right changes that, and switching back follows the computer again.

The app keeps running in the background until you press Quit.

## Command line

Planning, sending and checking also work without the browser: run
`rovets-trainer help`. On Linux
without a keychain, set `ROVETS_TRAINER_INTERVALS_KEY` to your API key.

## Build from source

Needs Go 1.27 or later.

    go test ./...
    go build ./cmd/rovets-trainer
    packaging/mac/build.sh        # on a Mac, makes "Rovets Trainer.app"

## Code layout

| Folder | Purpose |
|---|---|
| `cmd/rovets-trainer` | Opening the app, and the command line |
| `internal/web` | The pages |
| `internal/app` | What the rider can do, shared by both |
| `internal/plan` | Planning rules and engine, no network or database |
| `internal/workout` | Workout model, no network or database |
| `internal/readiness` | Daily check of health data, no network or database |
| `internal/store` | Plan database (SQLite) |
| `internal/publish` | Sending the plan to the intervals.icu calendar |
| `internal/config` | Rider profile file |
| `internal/intervals` | intervals.icu API |
| `internal/roundtrip` | Connection test |
| `internal/secrets` | System keychain |
| `internal/fakeintervals` | Stand-in for intervals.icu, for tests |
| `packaging/mac` | The Mac app |

## License

MIT, see [LICENSE](LICENSE).
