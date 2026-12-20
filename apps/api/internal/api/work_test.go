package api

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestWorkRates(t *testing.T) {
	s := workRule{Salary: 1500000, Mode: "five", Shift: workShift{Start: 540, End: 1080, Breaks: [][2]int{{720, 780}, {750, 780}}}}
	if s.static() != 8654 || s.Shift.net() != 480 {
		t.Fatal(s.static())
	}
	if actual, forecast := workRates(s.Salary, 0, 10, 22, 5400, 5760); actual != 7576 || forecast != 8065 {
		t.Fatal(actual, forecast)
	}
	if (workShift{Start: 1320, End: 240, Next: true, Breaks: [][2]int{{1410, 30}}}).net() != 300 {
		t.Fatal("night")
	}
}

func TestWorkCalendarSources(t *testing.T) {
	const fixture = `{"year":2026,"days":[{"date":"2026-01-01","name":"元旦","isOffDay":true},{"date":"2026-01-04","name":"元旦","isOffDay":false}]}`
	for _, raw := range []string{`{}`, `{"year":2026,"days":[]}`, `{"year":2026,"days":[{"name":"x","date":"2026-01-03"}]}`, `{"year":2026,"days":[{"date":"2026-01-01","name":"元旦","isOffDay":true},{"date":"2026-01-01","name":"元旦","isOffDay":false}]}`} {
		if _, err := parseHolidays([]byte(raw), 2026); err == nil {
			t.Fatal(raw)
		}
	}
	if _, err := parseHolidays([]byte(fixture), 2027); err == nil {
		t.Fatal("wrong year accepted")
	}
	ts, c, d := newTestServerWithOptions(t, Options{Clock: func() time.Time { return time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC) }})
	defer d.Close()
	defer ts.Close()
	a := New(d)
	ctx := context.Background()
	if err := a.storeWorkYear(ctx, 2026, "fixture", []byte(fixture)); err != nil {
		t.Fatal(err)
	}
	if err := a.storeWorkYear(ctx, 2026, "fixture", []byte("{}")); err == nil {
		t.Fatal("invalid update")
	}
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if err := a.refreshWorkYear(stop, 2026); err == nil {
		t.Fatal("cancellation")
	}
	const path = "/api/v1/work/"
	rule := workRule{Salary: 1500000, Mode: "five", Shift: workShift{Start: 540, End: 1020}}
	c.mustOK("PUT", path+"settings/2026-01", rule)
	rule.Salary = 1800000
	c.mustOK("PUT", path+"settings/2026-02", rule)
	jan := c.mustOK("GET", path+"calendar?month=2026-01", nil)
	days := jan["days"].([]any)
	if days[0].(map[string]any)["planned"] != false || days[3].(map[string]any)["planned"] != true || number(jan["static_minor"]) != 8654 {
		t.Fatal("bad holiday schedule or history")
	}
	if number(c.mustOK("GET", path+"calendar?month=2026-02", nil)["static_minor"]) != 10385 {
		t.Fatal("new salary")
	}
	if code, _ := c.do("PUT", path+"days/2026-02-03", workRecord{Kind: "rest"}); code != 400 {
		t.Fatal("future write", code)
	}
	if d.IsMySQL() {
		return
	}
	if _, err := d.Exec("CREATE TRIGGER work_fail BEFORE INSERT ON audit_logs BEGIN SELECT RAISE(ABORT,'audit unavailable'); END"); err != nil {
		t.Fatal(err)
	}
	if code, _ := c.do("PUT", path+"days/2026-01-01", workRecord{Kind: "extra", Shift: rule.Shift}); code != 500 {
		t.Fatal(code)
	}
	for _, table := range []string{"work_day_records", "journal_entries", "transactions"} {
		var count int
		if err := d.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal(table, count, err)
		}
	}
}

func TestWorkAlternation(t *testing.T) {
	rule := workRule{Salary: 1500000, Mode: "alternate", Anchor: "2026-12-28", Long: true, Shift: workShift{Start: 540, End: 1020}}
	if rule.static() != 7867 {
		t.Fatal(rule.static())
	}
	for day, want := range map[string]bool{"2026-12-26": false, "2027-01-02": true, "2027-01-09": false} {
		d, _ := time.Parse(time.DateOnly, day)
		if rule.planned(d) != want {
			t.Fatal(day)
		}
	}
}
func TestWorkPrivate(t *testing.T) {
	ts, c, d := newTestServerWithOptions(t, Options{Clock: func() time.Time { return time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC) }})
	defer d.Close()
	defer ts.Close()
	const path = "/api/v1/work/"
	member := newMemberClient(t, ts, c, "workmate", "StrongPass987!")
	rule := workRule{Salary: 1500000, Mode: "five", Shift: workShift{Start: 540, End: 1020}}
	c.mustOK("PUT", path+"settings/2026-12", rule)
	if code, _ := c.do("PUT", path+"settings/2026-12", rule); code != 409 {
		t.Fatal(code)
	}
	if len(member.mustOK("GET", path+"settings", nil)["items"].([]any)) != 0 {
		t.Fatal("leak")
	}
	rec := workRecord{Kind: "extra", Shift: rule.Shift, Pay: 80000}
	c.mustOK("PUT", path+"days/2026-12-12", rec)
	got := c.mustOK("GET", path+"calendar?month=2026-12", nil)
	if number(got["planned"]) != 23 || number(got["minutes"]) != 7200 {
		t.Fatal(got)
	}
	if code, _ := member.do("DELETE", path+"days/2026-12-12?revision=1", nil); code == 200 {
		t.Fatal("other user")
	}
	rec.Revision = 1
	rec.Kind = "work"
	c.mustOK("PUT", path+"days/2026-12-12", rec)
	got = c.mustOK("GET", path+"calendar?month=2026-12", nil)
	if number(got["planned"]) != 24 || number(got["minutes"]) != 7200 {
		t.Fatal(got)
	}
	c.mustOK("DELETE", path+"days/2026-12-12?revision=2", nil)
	rule.Salary = 1800000
	member.mustOK("PUT", path+"settings/2026-12", rule)
	member.mustOK("PUT", path+"days/2026-12-12", workRecord{Kind: "extra", Shift: rule.Shift, Pay: 80000})
	adminView := c.mustOK("GET", path+"calendar?month=2026-12", nil)
	if number(adminView["extra_minor"]) != 0 || number(adminView["static_minor"]) != 8654 {
		t.Fatal("admin read member data")
	}
}

func TestWorkHouseholdIsolation(t *testing.T) {
	e := newRemEnv(t, Options{SetupToken: testSetupToken})
	a := bootstrapHousehold(t, e, "alice").client(t, e.ts.URL)
	b := bootstrapHousehold(t, e, "bob").client(t, e.ts.URL)
	const path = "/api/v1/work/"
	s := workRule{Salary: 1500000, Mode: "custom", Mask: 31, Shift: workShift{Start: 540, End: 1020}}
	if res := a.call("PUT", path+"settings/2025-01", s, nil); res.Status != 200 {
		t.Fatal(res)
	}
	if res := b.call("GET", path+"calendar?month=2025-01", nil, nil); res.Status != 200 || res.Body["rule"] != nil {
		t.Fatal("cross-household read", res.Status)
	}
	s.Revision = 1
	if res := b.call("PUT", path+"settings/2025-01", s, nil); res.Status != 409 {
		t.Fatal("cross-household update", res.Status)
	}
}

func TestWorkLiveCalendar(t *testing.T) {
	if os.Getenv("TINYNEST_TEST_LIVE_HOLIDAYS") != "1" {
		t.Skip("opt-in external data check")
	}
	e := newRemEnv(t, Options{})
	ctx := context.Background()
	if err := e.a.refreshWorkYear(ctx, 2026); err != nil {
		t.Fatal(err)
	}
	days, stamp, err := e.a.workHolidays(ctx, 2026)
	if err != nil || stamp == 0 {
		t.Fatal("cache read", err)
	}
	for date, want := range map[string]bool{"2026-01-01": true, "2026-01-04": false} {
		if h := days[date]; h.Off == nil || *h.Off != want {
			t.Fatal(date)
		}
	}
	t.Logf("verified %d holiday calendar entries", len(days))
}
