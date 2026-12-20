package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

type workShift struct {
	Start  int      `json:"start"`
	End    int      `json:"end"`
	Next   bool     `json:"next"`
	Breaks [][2]int `json:"breaks"`
}

// Expand breaks across midnight, marking each minute at most once.
func (s workShift) net() int {
	if min(s.Start, s.End) < 0 || max(s.Start, s.End) >= 1440 || len(s.Breaks) > 24 {
		return 0
	}
	end := s.End
	if s.Next {
		end += 1440
	}
	if end <= s.Start || end-s.Start > 1440 {
		return 0
	}
	var rest [1440]bool
	for _, b := range s.Breaks {
		if min(b[0], b[1]) < 0 || max(b[0], b[1]) >= 1440 || b[0] == b[1] {
			return 0
		}
		for i := b[0]; i != b[1]; i = (i + 1) % 1440 {
			rest[i] = true
		}
	}
	n := 0
	for i := s.Start; i < end; i++ {
		if !rest[i%1440] {
			n++
		}
	}
	return n
}

type workRule struct {
	Month     string    `json:"month"`
	Revision  int64     `json:"revision"`
	Salary    int64     `json:"salary_minor"`
	BeforeTax bool      `json:"before_tax"`
	Mode      string    `json:"mode"`
	Mask      int       `json:"mask"`
	Anchor    string    `json:"anchor"`
	Long      bool      `json:"long"`
	Shift     workShift `json:"shift"`
}

type workRecord struct {
	Revision int64     `json:"revision"`
	Kind     string    `json:"kind"`
	Shift    workShift `json:"shift"`
	Pay      int64     `json:"pay_minor"`
}

func (s workRule) planned(d time.Time) bool {
	wd := (int(d.Weekday()) + 6) % 7
	switch s.Mode {
	case "five":
		return wd < 5
	case "six":
		return wd < 6
	case "custom":
		return s.Mask&(1<<wd) != 0
	case "alternate":
		anchor, e := time.Parse(time.DateOnly, s.Anchor)
		if e != nil {
			return false
		}
		monday := d.AddDate(0, 0, -wd)
		return wd < 5 || wd == 5 && (((monday.Unix()-anchor.Unix())/604800)%2 == 0) == s.Long
	}
	return false
}

func rounded(n, d int64) int64 {
	if d <= 0 {
		return 0
	}
	return (n + d/2) / d
}
func (s workRule) static() int64 {
	if s.Mode == "custom" && (s.Mask < 1 || s.Mask > 127) {
		return 0
	}
	if s.Mode == "alternate" {
		a, e := time.Parse(time.DateOnly, s.Anchor)
		if e != nil || a.Weekday() != time.Monday {
			return 0
		}
	}
	n := 0
	for i := 1; i <= 14; i++ {
		if s.planned(time.Date(2024, 1, i, 0, 0, 0, 0, time.UTC)) {
			n++
		}
	}
	return rounded(s.Salary*1440, int64(52*n*s.Shift.net()))
}
func workRates(salary, extra int64, passed, planned, minutes, left int) (int64, int64) {
	return rounded((salary*int64(passed)+extra*int64(planned))*60, int64(planned*minutes)), rounded((salary+extra)*60, int64(minutes+left))
}

const workScope = " WHERE household_id=? AND user_id=? "

func (a *API) rules(r *http.Request) ([]workRule, error) {
	p, _ := principal(r)
	rows, e := a.DB.QueryContext(r.Context(), "SELECT period_key,data_json,revision FROM work_settings"+workScope+"ORDER BY period_key DESC", p.HouseholdID, p.UserID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []workRule{}
	for rows.Next() {
		var rule workRule
		var raw []byte
		var month string
		var rev int64
		if e = rows.Scan(&month, &raw, &rev); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &rule); e != nil {
			return nil, e
		}
		rule.Month = month
		rule.Revision = rev
		items = append(items, rule)
	}
	return items, rows.Err()
}
func (a *API) workSettings(w http.ResponseWriter, r *http.Request) {
	items, e := a.rules(r)
	if e != nil {
		internalErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "today": a.businessDate()})
}
func (a *API) saveWork(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	ctx := r.Context()
	key := r.PathValue("month")
	table := "work_settings"
	var rev int64
	var raw []byte
	deleting := r.Method == "DELETE"
	invalid := func() { writeErr(w, 400, "invalid_work", "请检查日期、金额、班次和休息时段") }
	if key != "" {
		var s workRule
		if _, e := time.Parse("2006-01", key); e != nil || key < "1900-01" || decode(r, &s) != nil || s.Salary < 1 || s.Salary > 9999999999 || s.static() == 0 {
			invalid()
			return
		}
		rev = s.Revision
		s.Month = key
		raw, _ = json.Marshal(s)
	} else {
		key = r.PathValue("date")
		table = "work_day_records"
		if _, e := time.Parse(time.DateOnly, key); e != nil || key > a.businessDate() {
			invalid()
			return
		}
		if deleting {
			rev, _ = strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
			if rev <= 0 {
				invalid()
				return
			}
		} else {
			var x workRecord
			if decode(r, &x) != nil || x.Pay < 0 || x.Pay > 9999999999 {
				invalid()
				return
			}
			switch x.Kind {
			case "rest":
				x.Pay = 0
				x.Shift = workShift{}
			case "work", "extra":
				if x.Shift.net() == 0 {
					invalid()
					return
				}
			default:
				invalid()
				return
			}
			var one int
			e := a.DB.QueryRowContext(ctx, "SELECT 1 FROM work_settings"+workScope+"AND period_key<=? LIMIT 1", p.HouseholdID, p.UserID, key[:7]).Scan(&one)
			if errors.Is(e, sql.ErrNoRows) {
				invalid()
				return
			}
			if e != nil {
				internalErr(w, e)
				return
			}
			rev = x.Revision
			raw, _ = json.Marshal(x)
		}
	}
	if rev < 0 {
		invalid()
		return
	}
	// Table names are fixed above. Never accept an owner from the request.
	e := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var res sql.Result
		var err error
		match := workScope + "AND period_key=? AND revision=?"
		switch {
		case deleting:
			res, err = tx.ExecContext(ctx, "DELETE FROM work_day_records"+match, p.HouseholdID, p.UserID, key, rev)
		case rev == 0:
			suffix := " ON CONFLICT(household_id,user_id,period_key) DO NOTHING"
			if a.DB.IsMySQL() {
				suffix = " ON DUPLICATE KEY UPDATE revision=revision"
			}
			res, err = tx.ExecContext(ctx, "INSERT INTO "+table+"(household_id,user_id,period_key,data_json,revision) VALUES(?,?,?,?,1)"+suffix, p.HouseholdID, p.UserID, key, string(raw))
		default:
			res, err = tx.ExecContext(ctx, "UPDATE "+table+" SET data_json=?,revision=revision+1"+match, string(raw), p.HouseholdID, p.UserID, key, rev)
		}
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errConflict
		}
		return audit(ctx, tx, p, "work."+r.Method, table, "", "{}")
	})
	if errors.Is(e, errConflict) {
		writeErr(w, 409, "work_conflict", "记录已变化，请刷新后重试")
		return
	}
	if e != nil {
		internalErr(w, e)
		return
	}
	if table == "work_settings" {
		a.workSettings(w, r)
		return
	}
	a.renderWork(w, r, key[:7])
}

func (a *API) workMonth(w http.ResponseWriter, r *http.Request) {
	a.renderWork(w, r, r.URL.Query().Get("month"))
}

type workDay struct {
	Date    string      `json:"date"`
	Label   string      `json:"label"`
	Planned bool        `json:"planned"`
	Minutes int         `json:"minutes"`
	Record  *workRecord `json:"record"`
}

func (a *API) renderWork(w http.ResponseWriter, r *http.Request, month string) {
	start, e := time.Parse("2006-01", month)
	if e != nil || month < "1900-01" {
		writeErr(w, 400, "invalid_month", "月份无效")
		return
	}
	items, e := a.rules(r)
	if e != nil {
		internalErr(w, e)
		return
	}
	today := a.businessDate()
	result := map[string]any{"today": today, "month": month}
	var s workRule
	for _, v := range items {
		if v.Month <= month {
			s = v
			break
		}
	}
	if s.Month == "" {
		writeJSON(w, 200, result)
		return
	}
	result["rule"] = s
	holidays, stamp, e := a.workHolidays(r.Context(), start.Year())
	if e != nil {
		internalErr(w, e)
		return
	}
	result["fetched"] = stamp
	p, _ := principal(r)
	rows, e := a.DB.QueryContext(r.Context(), "SELECT period_key,data_json,revision FROM work_day_records"+workScope+"AND period_key BETWEEN ? AND ?", p.HouseholdID, p.UserID, month+"-01", month+"-31")
	if e != nil {
		internalErr(w, e)
		return
	}
	defer rows.Close()
	records := map[string]*workRecord{}
	for rows.Next() {
		var date string
		var raw []byte
		var x workRecord
		var rev int64
		if e = rows.Scan(&date, &raw, &rev); e != nil {
			internalErr(w, e)
			return
		}
		if e = json.Unmarshal(raw, &x); e != nil {
			internalErr(w, e)
			return
		}
		x.Revision = rev
		records[date] = &x
	}
	if e = rows.Err(); e != nil {
		internalErr(w, e)
		return
	}
	var days []workDay
	var extra int64
	var planned, passed, minutes, left, estimated int
	standard := s.Shift.net()
	for d := start; d.Month() == start.Month(); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		day := workDay{Date: key, Planned: s.planned(d), Record: records[key]}
		if h, ok := holidays[key]; ok {
			day.Planned = !*h.Off
			day.Label = h.Name
			if day.Planned {
				day.Label += "补班"
			}
		}
		if x := day.Record; x != nil {
			day.Planned = x.Kind == "work"
			day.Minutes = x.Shift.net()
			extra += x.Pay
		} else if day.Planned {
			day.Minutes = standard
			if key <= today {
				estimated++
			}
		}
		if day.Planned {
			planned++
			if key <= today {
				passed++
			}
		}
		if key <= today {
			minutes += day.Minutes
		} else {
			left += day.Minutes
		}
		days = append(days, day)
	}
	actual, forecast := workRates(s.Salary, extra, passed, planned, minutes, left)
	result["days"] = days
	result["planned"] = planned
	result["passed"] = passed
	result["minutes"] = minutes
	result["left"] = left
	result["estimated"] = estimated
	result["static_minor"] = s.static()
	result["extra_minor"] = extra
	if minutes > 0 && planned > 0 {
		result["actual_minor"] = actual
	}
	if minutes+left > 0 && planned > 0 {
		result["forecast_minor"] = forecast
	}
	writeJSON(w, 200, result)
}
