package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

type holiday struct {
	Name string
	Date string
	Off  *bool `json:"isOffDay"`
}

func parseHolidays(raw []byte, year int) (map[string]holiday, error) {
	var file struct {
		Year int
		Days []holiday
	}
	invalid := errors.New("invalid holiday calendar")
	if json.Unmarshal(raw, &file) != nil || file.Year != year || len(file.Days) == 0 {
		return nil, invalid
	}
	days := map[string]holiday{}
	for _, h := range file.Days {
		d, e := time.Parse(time.DateOnly, h.Date)
		if e != nil || d.Year() != year || h.Off == nil || h.Name == "" || len(h.Name) > 120 || days[h.Date].Off != nil {
			return nil, invalid
		}
		days[h.Date] = h
	}
	return days, nil
}
func (a *API) workHolidays(ctx context.Context, year int) (map[string]holiday, int64, error) {
	var raw []byte
	var stamp int64
	e := a.DB.QueryRowContext(ctx, "SELECT days_json,fetched_at FROM work_calendar_years WHERE calendar_year=?", year).Scan(&raw, &stamp)
	if errors.Is(e, sql.ErrNoRows) {
		// Historical backfill is read-through, with at most one attempt per
		// missing year per hour. Never send a user identifier upstream.
		if a.opts.WorkHistorySync && year < a.businessToday().Year() {
			now := a.now().Unix()
			prev, _ := a.workAttempts.LoadOrStore(year, int64(0))
			if prev.(int64) <= now && a.workAttempts.CompareAndSwap(year, prev, now+3600) {
				if err := a.refreshWorkYear(ctx, year); err == nil {
					return a.workHolidays(ctx, year)
				}
			}
		}
		return nil, 0, nil
	}
	if e != nil {
		return nil, 0, e
	}
	days, e := parseHolidays(raw, year)
	if e != nil {
		return nil, 0, nil
	}
	return days, stamp, nil
}
func (a *API) refreshWorkYear(ctx context.Context, year int) error {
	url := fmt.Sprintf("https://raw.githubusercontent.com/NateScarlet/holiday-cn/master/%d.json", year)
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return e
	}
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("calendar HTTP %d", res.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 60001))
	if e != nil {
		return e
	}
	if len(raw) > 60000 {
		return errors.New("oversized calendar")
	}
	return a.storeWorkYear(ctx, year, url, raw)
}

func (a *API) storeWorkYear(ctx context.Context, year int, url string, raw []byte) error {
	if _, e := parseHolidays(raw, year); e != nil {
		return e
	}
	suffix := " ON CONFLICT(calendar_year) DO UPDATE SET days_json=excluded.days_json,digest=excluded.digest,fetched_at=excluded.fetched_at,source_url=excluded.source_url"
	if a.DB.IsMySQL() {
		suffix = " ON DUPLICATE KEY UPDATE days_json=VALUES(days_json),digest=VALUES(digest),fetched_at=VALUES(fetched_at),source_url=VALUES(source_url)"
	}
	_, e := a.DB.ExecContext(ctx, "INSERT INTO work_calendar_years(calendar_year,source_url,fetched_at,digest,days_json) VALUES(?,?,?,?,?)"+suffix, year, url, a.now().Unix(), fmt.Sprintf("%x", sha256.Sum256(raw)), string(raw))
	return e
}
func (a *API) StartWorkCalendar(ctx context.Context) {
	go func() {
		for ctx.Err() == nil {
			now := a.businessToday()
			if err := a.refreshWorkYear(ctx, now.Year()); err != nil {
				slog.Warn("work calendar refresh failed", "error", err)
			}
			next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(a.businessToday())):
			}
		}
	}()
}
