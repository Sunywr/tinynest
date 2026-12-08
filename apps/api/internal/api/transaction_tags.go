package api

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var transactionTagPattern = regexp.MustCompile(`(?:^|[\s\p{Z}\x{0085}\x{FEFF}])[#＃]([\p{L}\p{M}\p{N}_-]+)`)

type transactionTagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Each tag counts once per transaction, including legacy hashtags in notes.
func countTransactionTags(counts map[string]transactionTagCount, note, query string) {
	seen := make(map[string]bool)
	for _, match := range transactionTagPattern.FindAllStringSubmatch(note, -1) {
		key := strings.ToLower(match[1])
		if seen[key] || !strings.Contains(key, query) {
			continue
		}
		seen[key] = true
		entry := counts[key]
		if entry.Tag == "" || match[1] < entry.Tag {
			entry.Tag = match[1]
		}
		entry.Count++
		counts[key] = entry
	}
}

func sortedTransactionTags(counts map[string]transactionTagCount) []transactionTagCount {
	items := make([]transactionTagCount, 0, len(counts))
	for _, item := range counts {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return strings.ToLower(items[i].Tag) < strings.ToLower(items[j].Tag)
	})
	return items
}

func (a *API) handleTransactionTagSearch(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	query := strings.ToLower(strings.TrimLeft(strings.TrimSpace(r.URL.Query().Get("q")), "#＃"))
	if utf8.RuneCountInString(query) > 200 {
		writeErr(w, 400, "invalid_request", "标签搜索词过长")
		return
	}
	sqlQuery := `
  SELECT note FROM transactions
  WHERE household_id=? AND status='posted' AND (note LIKE '%#%' OR note LIKE '%＃%')`
	args := []any{p.HouseholdID}
	if query != "" {
		escape := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
		sqlQuery += ` AND LOWER(note) LIKE ? ESCAPE '!'`
		args = append(args, "%"+escape.Replace(query)+"%")
	}
	rows, err := a.DB.QueryContext(r.Context(), sqlQuery, args...)
	if err != nil {
		internalErr(w, err)
		return
	}
	defer rows.Close()
	counts := make(map[string]transactionTagCount)
	for rows.Next() {
		var note string
		if err := rows.Scan(&note); err != nil {
			internalErr(w, err)
			return
		}
		countTransactionTags(counts, note, query)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, err)
		return
	}
	items := sortedTransactionTags(counts)
	if len(items) > 8 {
		items = items[:8]
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
