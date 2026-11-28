package output

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// sourceDateEpoch returns the timestamp SOURCE_DATE_EPOCH pins, if any.
//
// https://reproducible-builds.org/specs/source-date-epoch/ — distributions and
// CI pipelines rebuild the same sources and compare the artifacts byte for
// byte, which a timestamp taken from the clock defeats. internal/pdf and
// internal/typst already honor it; the ePub and the site sitemap did not.
func sourceDateEpoch() (time.Time, bool) {
	raw := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH"))
	if raw == "" {
		return time.Time{}, false
	}
	secs, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(secs, 0).UTC(), true
}

// buildTime is SOURCE_DATE_EPOCH when set, and the current time otherwise.
func buildTime() time.Time {
	if t, ok := sourceDateEpoch(); ok {
		return t
	}
	return time.Now().UTC()
}
