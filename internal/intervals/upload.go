package intervals

import "time"

// UploadState says how far a planned workout has got on its way to Garmin.
type UploadState int

const (
	UploadUnknown UploadState = iota
	UploadLater               // more than a week ahead, Garmin gets it later
	UploadWaiting             // changed after the last upload
	Uploaded
	UploadFailed
)

// Upload is the state of one workout. At is the time of the last upload.
type Upload struct {
	State   UploadState
	Changed time.Time
	At      time.Time
	Problem string
}

// UploadOf compares when a workout last changed with the last Garmin upload.
// It can't prove that the device has the workout, only that it was sent.
func UploadOf(e Event, lastUpload string, now time.Time) Upload {
	changed, err1 := time.Parse(time.RFC3339, e.Updated)
	at, err2 := time.Parse(time.RFC3339, lastUpload)
	u := Upload{Changed: changed.In(now.Location()), At: at.In(now.Location())}
	switch {
	case len(e.PushErrors) > 0:
		u.State, u.Problem = UploadFailed, e.PushErrors[0].Service+": "+e.PushErrors[0].Message
	case e.Start >= now.AddDate(0, 0, 7).Format(time.DateOnly):
		u.State = UploadLater
	case err1 != nil:
		u.State = UploadUnknown
	case err2 != nil || at.Before(changed):
		u.State = UploadWaiting
	default:
		u.State = Uploaded
	}
	return u
}
