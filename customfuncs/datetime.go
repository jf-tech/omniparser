package customfuncs

import (
	"fmt"
	"strconv"
	"time"

	"github.com/jf-tech/go-corelib/caches"
	"github.com/jf-tech/go-corelib/times"

	"github.com/jf-tech/omniparser/transformctx"
)

const (
	rfc3339NoTZ = "2006-01-02T15:04:05"
	second      = "SECOND"
	millisecond = "MILLISECOND"
)

// parseDateTime parse in an input datetime string and returns a time.Time and a flag indicate there
// is tz in it or not.
//
// If layout is specified, then parseDateTime will parse datetime string using the supplied layout
// (time.Parse); otherwise, it will default to times.SmartParse.
//
// On the SmartParse path, if datetime string contains tz info in it (such as 'Z', or '-America/New_York'
// etc., or '-0700', etc.) then fromTZ is IGNORED. On the layout path, tz presence is taken solely from
// layoutHasTZ (the caller's layoutTZ flag), not by inspecting the parsed value. Otherwise, the datetime
// string will be parsed in with its face value y/m/d/h/m/s and bonded with the fromTZ, if fromTZ isn't "".
//
// Once datetime is parsed (and fromTZ bonded if needed), then it will be converted into toTZ, if toTZ isn't
// "".
func parseDateTime(datetime, layout string, layoutHasTZ bool, fromTZ, toTZ string) (time.Time, bool, error) {
	var t time.Time
	var hasTZ bool
	var err error
	if layout == "" {
		t, hasTZ, err = times.SmartParse(datetime)
		if err != nil {
			return time.Time{}, false, err
		}
	} else {
		t, err = time.Parse(layout, datetime)
		if err != nil {
			return time.Time{}, false, err
		}
		hasTZ = layoutHasTZ
	}
	// Only use fromTZ if the original t doesn't have tz info baked in.
	if !hasTZ && fromTZ != "" {
		t, err = times.OverwriteTZ(t, fromTZ)
		if err != nil {
			return time.Time{}, false, err
		}
		hasTZ = true
	}
	if toTZ != "" {
		if hasTZ {
			t, err = times.ConvertTZ(t, toTZ)
		} else {
			t, err = times.OverwriteTZ(t, toTZ)
			hasTZ = true
		}
		if err != nil {
			return time.Time{}, false, err
		}
	}
	return t, hasTZ, nil
}

func rfc3339(t time.Time, hasTZ bool) string {
	if hasTZ {
		return t.Format(time.RFC3339)
	}
	return t.Format(rfc3339NoTZ)
}

// DateTimeToRFC3339 parses a 'datetime' string intelligently, normalizes and returns it in RFC3339 format.
// Parsing uses times.SmartParse: portable TZ suffixes are 'Z', numeric offsets, and a '-' plus a zone name
// from SmartParse's timezone list (IANA names such as 'America/New_York', plus some legacy names such as
// 'EST' and 'MST'). Abbreviations such as 'PST' or 'CST' are not accepted as datetime suffixes.
// 'fromTZ' is only used if 'datetime' doesn't contain TZ info; if not specified, the parser will keep the
// original TZ (or lack of it) of 'datetime'. 'fromTZ' and 'toTZ' are loaded with time.LoadLocation; use
// IANA names such as 'America/Los_Angeles'. Abbreviations such as 'PST' or 'CST' typically fail.
// 'toTZ' decides what TZ the output RFC3339 date time will be in.
func DateTimeToRFC3339(_ *transformctx.Ctx, datetime, fromTZ, toTZ string) (string, error) {
	if datetime == "" {
		return "", nil
	}
	t, hasTZ, err := parseDateTime(datetime, "", false, fromTZ, toTZ)
	if err != nil {
		return "", err
	}
	return rfc3339(t, hasTZ), nil
}

// DateTimeLayoutToRFC3339 parses a 'datetime' string according a given 'layout' and normalizes and returns it
// in RFC3339 format. 'layout' is passed to Go's time.Parse. Portable timezone tokens in 'layout' are numeric
// offsets (such as -0700, -07:00, or -07) and Z. Zone abbreviations such as PST or CST (layout token MST) are
// not reliably supported: time.Parse resolves an abbreviation only when the host local zone's zoneinfo defines
// that name; otherwise it silently records the abbreviation with offset 0 and returns no error. IANA names
// such as America/Los_Angeles are not timezone tokens in a Go layout; they match as literal text and do not
// set the parsed zone. 'layoutTZ' specifies whether the 'layout' contains timezone info; note 'layoutTZ' is a
// string with two possible values "true" or "false". When 'layoutTZ' is "true", 'fromTZ' is ignored and cannot
// correct a mis-parsed abbreviation. Prefer a layout with a numeric offset; or parse with layoutTZ "false" and
// supply the real IANA zone via 'fromTZ'; or map the abbreviation to an IANA zone or offset in the schema
// (see extensions/omniv21/samples/edi/1_canadapost_edi_214.schema.json, which maps codes such as PST to
// Etc/GMT+8). 'fromTZ' is only used if 'layoutTZ' is "false"; if not specified, the parser will keep the
// original TZ (or lack of it) of the parsed value. 'fromTZ' and 'toTZ' are loaded with time.LoadLocation; use
// IANA names such as America/Los_Angeles. 'toTZ' decides what TZ the output RFC3339 date time will be in.
func DateTimeLayoutToRFC3339(_ *transformctx.Ctx, datetime, layout, layoutTZ, fromTZ, toTZ string) (string, error) {
	layoutTZFlag := false
	if layout != "" && layoutTZ != "" {
		var err error
		layoutTZFlag, err = strconv.ParseBool(layoutTZ)
		if err != nil {
			return "", err
		}
	}
	if datetime == "" {
		return "", nil
	}
	t, hasTZ, err := parseDateTime(datetime, layout, layoutTZFlag, fromTZ, toTZ)
	if err != nil {
		return "", err
	}
	return rfc3339(t, hasTZ), nil
}

const (
	epochUnitMilliseconds = "MILLISECOND"
	epochUnitSeconds      = "SECOND"
)

// DateTimeToEpoch parses a 'datetime' string intelligently, and returns its epoch number. Parsing and
// 'fromTZ' follow the same rules as DateTimeToRFC3339. 'fromTZ' is only used if 'datetime' doesn't
// contain TZ info; if not specified, the parser will keep the original TZ (or lack of it) of
// 'datetime'. 'unit' determines the time unit resolution of the output epoch number.
func DateTimeToEpoch(_ *transformctx.Ctx, datetime, fromTZ, unit string) (string, error) {
	if datetime == "" {
		return "", nil
	}
	t, _, err := parseDateTime(datetime, "", false, fromTZ, "")
	if err != nil {
		return "", err
	}
	switch unit {
	case epochUnitMilliseconds:
		return strconv.FormatInt(t.Unix()*1000+int64(t.Nanosecond())/int64(time.Millisecond), 10), nil
	case epochUnitSeconds:
		return strconv.FormatInt(t.Unix(), 10), nil
	default:
		return "", fmt.Errorf("unknown epoch unit '%s'", unit)
	}
}

// EpochToDateTimeRFC3339 translates the 'epoch' timestamp under the given 'unit' into an RFC3339 formatted
// datetime string in the given timezone 'tz', if specified. 'tz' is loaded with time.LoadLocation; use an
// IANA name such as 'America/Los_Angeles'. If 'tz' is omitted, the output is in UTC.
func EpochToDateTimeRFC3339(_ *transformctx.Ctx, epoch, unit string, tz ...string) (string, error) {
	if epoch == "" {
		return "", nil
	}
	if len(tz) > 1 {
		return "", fmt.Errorf("cannot specify tz argument more than once")
	}
	n, err := strconv.ParseInt(epoch, 10, 64)
	if err != nil {
		return "", err
	}
	timezone := "UTC"
	if len(tz) == 1 {
		timezone = tz[0]
	}
	loc, err := caches.GetTimeLocation(timezone)
	if err != nil {
		return "", err
	}
	var t time.Time
	switch unit {
	case epochUnitSeconds:
		t = time.Unix(n, 0)
	case epochUnitMilliseconds:
		t = time.Unix(n/1000, n%1000*int64(time.Millisecond))
	default:
		return "", fmt.Errorf("unknown epoch unit '%s'", unit)
	}
	return rfc3339(t.In(loc), true), nil
}

// Now returns the current time in UTC in RFC3339 format.
func Now(_ *transformctx.Ctx) (string, error) {
	return rfc3339(time.Now().UTC(), true), nil
}
