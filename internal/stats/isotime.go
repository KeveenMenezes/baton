package stats

import (
	"math/big"
	"time"
	"unicode/utf8"
)

// pyISOTimestamp is datetime.fromisoformat(s).timestamp() of Python 3.11+ (the grammar stats.py relies on):
// a date (YYYY-MM-DD, YYYYMMDD, YYYY-Www[-D], YYYYWww[D]), optionally any one character and a time (HH, HH:MM,
// HH:MM:SS, HHMM, HHMMSS, with a fraction after the seconds: . or , and digits, kept to microseconds; 24:00 is the
// next midnight) and an offset (+/- and the same time forms, under 24 h). Without an offset the time is local, as
// a naive datetime's timestamp(). Reduced dates (YYYY-MM), ordinal dates and fractional hours or minutes are
// refused, as in Python. Not copied: CPython's C parser also lets one stray character stand between the time and
// the offset ("10:20:30T+03:00", "14:43:506+01"), which it refuses without the offset.
func pyISOTimestamp(s string) (float64, bool) {
	y, mo, d, n, ok := isoDate(s)
	if !ok {
		return 0, false
	}
	var h, mi, sec, us int
	off, aware := 0, false
	if n < len(s) {
		rest := s[n:]
		_, size := utf8.DecodeRuneInString(rest) // the separator: any one character
		rest = rest[size:]
		if rest == "" {
			return 0, false
		}
		t, tz := rest, ""
		for i := 0; i < len(rest); i++ {
			if rest[i] == '+' || rest[i] == '-' {
				t, tz = rest[:i], rest[i:]
				break
			}
		}
		if h, mi, sec, us, ok = isoClock(t); !ok {
			return 0, false
		}
		if tz != "" {
			oh, om, os, ous, ok := isoClock(tz[1:])
			if !ok || oh > 23 {
				return 0, false
			}
			off = ((oh*60+om)*60+os)*1_000_000 + ous
			if tz[0] == '-' {
				off = -off
			}
			aware = true
		}
	}
	nextDay := false
	if h == 24 {
		if mi != 0 || sec != 0 || us != 0 {
			return 0, false
		}
		h, nextDay = 0, true
	}
	loc := time.Local
	if aware {
		loc = time.UTC
	} else if y == 1 && mo == 1 && d == 1 {
		return 0, false // a naive timestamp() probes the local offset a day earlier, before year 1: ValueError
	}
	t := time.Date(y, time.Month(mo), d, h, mi, sec, 0, loc)
	if nextDay {
		t = t.AddDate(0, 0, 1)
	}
	if aware {
		// (self - epoch).total_seconds(): Python divides the integer microseconds exactly, rounded once; float64
		// does too while they fit in 53 bits (any date after year 1684 or so), big.Rat past that
		total := t.Unix()*1_000_000 + int64(us) - int64(off)
		if total > -1<<53 && total < 1<<53 {
			return float64(total) / 1e6, true
		}
		f, _ := new(big.Rat).SetFrac64(total, 1_000_000).Float64()
		return f, true
	}
	// _mktime() + microsecond / 1e6
	return float64(t.Unix()) + float64(us)/1e6, true
}

// isoDate reads the date at the start of s: year, month, day and the bytes it used.
func isoDate(s string) (y, m, d, n int, ok bool) {
	if len(s) < 7 {
		return 0, 0, 0, 0, false
	}
	if y, ok = digits(s[:4]); !ok || y < 1 {
		return 0, 0, 0, 0, false
	}
	var week, wd int
	switch {
	case s[4] == '-' && len(s) >= 8 && s[5] == 'W':
		if week, ok = digits(s[6:8]); !ok {
			return 0, 0, 0, 0, false
		}
		wd, n = 1, 8
		if len(s) >= 10 && s[8] == '-' {
			if wd, ok = digits(s[9:10]); !ok {
				return 0, 0, 0, 0, false
			}
			n = 10
		}
	case s[4] == 'W':
		if week, ok = digits(s[5:7]); !ok {
			return 0, 0, 0, 0, false
		}
		wd, n = 1, 7
		if len(s) >= 8 && s[7] >= '0' && s[7] <= '9' {
			wd, n = int(s[7]-'0'), 8
		}
	case s[4] == '-':
		if len(s) < 10 || s[7] != '-' {
			return 0, 0, 0, 0, false
		}
		m, ok1 := digits(s[5:7])
		d, ok2 := digits(s[8:10])
		return y, m, d, 10, ok1 && ok2 && validDay(y, m, d)
	default:
		if len(s) < 8 {
			return 0, 0, 0, 0, false
		}
		m, ok1 := digits(s[4:6])
		d, ok2 := digits(s[6:8])
		return y, m, d, 8, ok1 && ok2 && validDay(y, m, d)
	}
	// an ISO week date, checked as _isoweek_to_gregorian does
	if wd < 1 || wd > 7 || week < 1 || week > 53 {
		return 0, 0, 0, 0, false
	}
	jan1 := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).Weekday()               // Sunday = 0, as toordinal() % 7
	longYear := jan1 == time.Thursday || (jan1 == time.Wednesday && leap(y)) // the years with an ISO week 53
	if week == 53 && !longYear {
		return 0, 0, 0, 0, false
	}
	jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.UTC)
	monday := jan4.AddDate(0, 0, -((int(jan4.Weekday()) + 6) % 7))
	t := monday.AddDate(0, 0, (week-1)*7+wd-1)
	if t.Year() > 9999 { // past date's range (the last ISO week of 9999 ends in 10000)
		return 0, 0, 0, 0, false
	}
	return t.Year(), int(t.Month()), t.Day(), n, true
}

// isoClock reads HH[:MM[:SS[.f]]] or HH[MM[SS[.f]]]: hour, minute, second and microseconds (the fraction cut at
// six digits).
func isoClock(t string) (h, m, s, us int, ok bool) {
	sep := len(t) > 2 && t[2] == ':'
	frac := ""
	for i := 0; i < len(t); i++ {
		if t[i] == '.' || t[i] == ',' {
			t, frac = t[:i], t[i+1:]
			if frac == "" {
				return 0, 0, 0, 0, false
			}
			break
		}
	}
	var parts []string
	if sep {
		for len(t) > 0 {
			if len(t) < 2 {
				return 0, 0, 0, 0, false
			}
			parts = append(parts, t[:2])
			t = t[2:]
			if t != "" {
				if t[0] != ':' {
					return 0, 0, 0, 0, false
				}
				t = t[1:]
				if t == "" {
					return 0, 0, 0, 0, false
				}
			}
		}
	} else {
		if len(t)%2 != 0 {
			return 0, 0, 0, 0, false
		}
		for ; len(t) > 0; t = t[2:] {
			parts = append(parts, t[:2])
		}
	}
	if len(parts) == 0 || len(parts) > 3 || (frac != "" && len(parts) != 3) {
		return 0, 0, 0, 0, false
	}
	v := [3]int{}
	for i, p := range parts {
		if v[i], ok = digits(p); !ok {
			return 0, 0, 0, 0, false
		}
	}
	if frac != "" {
		if len(frac) > 6 {
			if _, ok = digits(frac); !ok {
				return 0, 0, 0, 0, false
			}
			frac = frac[:6]
		}
		for len(frac) < 6 {
			frac += "0"
		}
		if us, ok = digits(frac); !ok {
			return 0, 0, 0, 0, false
		}
	}
	if v[0] > 24 || v[1] > 59 || v[2] > 59 {
		return 0, 0, 0, 0, false
	}
	return v[0], v[1], v[2], us, true
}

func digits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}

func leap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

func validDay(y, m, d int) bool {
	if m < 1 || m > 12 || d < 1 {
		return false
	}
	return d <= time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
