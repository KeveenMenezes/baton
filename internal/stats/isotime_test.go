package stats

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// testdata/isoformat.txt holds what Python 3.15 gives for each input (stats.py's ts_of): the port of
// datetime.fromisoformat(...).timestamp() is checked against it, naive times in America/Sao_Paulo.
func TestPyISOTimestamp(t *testing.T) {
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skip("no tz database")
	}
	saved := time.Local
	time.Local = sp
	t.Cleanup(func() { time.Local = saved })
	b, err := os.ReadFile("testdata/isoformat.txt")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if strings.HasPrefix(l, "# ") {
			continue
		}
		want, in, _ := strings.Cut(l, " ")
		got := "ERR"
		if v, ok := pyISOTimestamp(strings.ReplaceAll(in, "Z", "+00:00")); ok {
			got = strconv.FormatFloat(v, 'f', -1, 64)
			if !strings.Contains(got, ".") {
				got += ".0"
			}
		}
		if got != want {
			t.Errorf("%q: got %s, Python %s", in, got, want)
		}
		n++
	}
	if n < 400 {
		t.Fatalf("only %d cases read", n)
	}
}

// The forms the review found missing (f1): each is a timestamp now, so --days cuts those lines.
func TestTsOfForms(t *testing.T) {
	for _, s := range []string{`"2020-01-01T00:00Z"`, `"2020-01-01"`, `"2020-01-01T00:00:00+0000"`, `"20200101T000000Z"`,
		`"2026-12-13T10:20:30.123Z"`} {
		if _, ok := tsOf([]byte(s)); !ok {
			t.Errorf("%s: no timestamp", s)
		}
	}
	for _, s := range []string{`"2020-01"`, `"yesterday"`, `12`, `"2026-12-13T10:20:30."`} {
		if _, ok := tsOf([]byte(s)); ok {
			t.Errorf("%s: read as a timestamp", s)
		}
	}
}
