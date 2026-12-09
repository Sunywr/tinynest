package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type allocationSettings struct {
	Targets      []float64         `json:"targets"`
	Weights      [][]*float64      `json:"weights"`
	StockWeights []*float64        `json:"stockWeights"`
	Threshold    float64           `json:"threshold"`
	Assigned     map[string]string `json:"assigned"`
	Other        []struct {
		Name     string `json:"name"`
		Category string `json:"category"`
		Minor    int64  `json:"minor"`
	} `json:"other"`
}

func (s *allocationSettings) valid() bool {
	if s == nil || len(s.Targets) != 4 || len(s.Weights) != 4 || len(s.StockWeights) != 3 ||
		s.Threshold < 0 || s.Threshold > 100 || s.Assigned == nil || s.Other == nil {
		return false
	}
	for i, size := range []int{4, 2, 1, 1} {
		if len(s.Weights[i]) != size || s.Targets[i] < 0 || s.Targets[i] > 100 {
			return false
		}
	}
	for _, weights := range append(append([][]*float64(nil), s.Weights...), s.StockWeights) {
		for _, weight := range weights {
			if weight != nil && (*weight < 0 || *weight > 100) {
				return false
			}
		}
	}
	for _, item := range s.Other {
		if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Category) == "" ||
			item.Minor < 0 || item.Minor > 9007199254740991 {
			return false
		}
	}
	return true
}

type allocationConfig struct {
	Settings *allocationSettings `json:"settings"`
	Revision int64               `json:"revision"`
}

func (a *API) handleAssetAllocation(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	ctx := r.Context()
	var config allocationConfig
	if r.Method == http.MethodGet {
		var raw []byte
		err := a.DB.QueryRowContext(ctx, "SELECT settings_json, revision FROM asset_allocation_settings WHERE household_id=?", p.HouseholdID).Scan(&raw, &config.Revision)
		if err == nil {
			err = json.Unmarshal(raw, &config.Settings)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internalErr(w, err)
			return
		}
		writeJSON(w, 200, config)
		return
	}
	if decode(r, &config) != nil || config.Revision < 0 || !config.Settings.valid() {
		writeErr(w, 400, "invalid_request", "资产配置无效")
		return
	}
	raw, err := json.Marshal(config.Settings)
	if err != nil {
		internalErr(w, err)
		return
	}
	var result sql.Result
	if config.Revision == 0 {
		query := "INSERT INTO asset_allocation_settings(household_id, settings_json, revision) VALUES(?,?,1) ON CONFLICT(household_id) DO NOTHING"
		if a.DB.IsMySQL() {
			query = "INSERT INTO asset_allocation_settings(household_id, settings_json, revision) VALUES(?,?,1) ON DUPLICATE KEY UPDATE revision=revision"
		}
		result, err = a.DB.ExecContext(ctx, query, p.HouseholdID, string(raw))
	} else {
		result, err = a.DB.ExecContext(ctx, "UPDATE asset_allocation_settings SET settings_json=?, revision=revision+1 WHERE household_id=? AND revision=?", string(raw), p.HouseholdID, config.Revision)
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		internalErr(w, err)
		return
	}
	if changed != 1 {
		writeErr(w, 409, "allocation_conflict", "家庭资产配置已更新，请刷新后重试")
		return
	}
	config.Revision++
	writeJSON(w, 200, config)
}
