package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emmansun/gmsm/sm4"
)

var cmbFixedBasis = regexp.MustCompile(`^([0-9]+(?:\.[0-9]{1,2})?)\s*%(?:\s*[-–~～]\s*([0-9]+(?:\.[0-9]{1,2})?)\s*%)?$`)

var cmbHoldDays = regexp.MustCompile(`最短持有\s*([0-9]{1,4})\s*天|([0-9]{1,4})\s*天[）)]?\s*持有期`)
var cmbPercentNumber = regexp.MustCompile(`^-?[0-9]{1,3}(\.[0-9]{1,2})?$`)

type cmbCatalogPerformance struct {
	Periods []struct {
		Code      string `json:"zripCod"`
		Type      string `json:"zprfTyp"`
		Annual    string `json:"zyeaYld"`
		StartDate string `json:"znavBdt"`
	} `json:"tqilstw4z3"`
}

type cmbPeriodReturn struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	AnnualBP  int    `json:"annual_bp"`
	StartDate string `json:"start_date,omitempty"`
}

var cmbPeriodOrder = []struct {
	code, key, label string
}{
	{"A", "1m", "近一月"},
	{"B", "3m", "近三月"},
	{"C", "6m", "近半年"},
	{"D", "1y", "近一年"},
	{"J", "ytd", "今年以来"},
	{"E", "3y", "近三年"},
	{"F", "since", "成立以来"},
}

type cmbWealthScoreParts struct {
	Return    int `json:"return"`
	Basis     int `json:"basis"`
	Risk      int `json:"risk"`
	Liquidity int `json:"liquidity"`
	Threshold int `json:"threshold"`
}

type cmbCatalogProduct struct {
	Code            string                 `json:"code"`
	Name            string                 `json:"name"`
	Issuer          string                 `json:"orgName"`
	Risk            string                 `json:"risk"`
	Basis           string                 `json:"zbasPrf"`
	Minimum         string                 `json:"buynfq"`
	Currency        string                 `json:"ccynbr"`
	Public          string                 `json:"pubPrv"`
	Status          int                    `json:"prdsts"`
	Performance     *cmbCatalogPerformance `json:"pastPerf,omitempty"`
	PerformanceDate string                 `json:"zprfDat,omitempty"`
	UnderlyingCode  string                 `json:"ripcod,omitempty"`
	HoldDays        *int                   `json:"hold_days,omitempty"`
	YearReturnBP    *int                   `json:"year_return_bp,omitempty"`
	PeriodReturns   []cmbPeriodReturn      `json:"period_returns,omitempty"`
	Score           int                    `json:"score"`
	Recommendation  string                 `json:"recommendation,omitempty"`
	ScoreBreakdown  *cmbWealthScoreParts   `json:"score_breakdown,omitempty"`
	ScoreNote       string                 `json:"score_note,omitempty"`
}

func (a *API) handleCmbWealthCatalog(w http.ResponseWriter, r *http.Request) {
	keyword := strings.TrimSpace(r.URL.Query().Get("q"))
	risk := r.URL.Query().Get("risk")
	if keyword == "" || len([]rune(keyword)) > 80 || (risk != "R1" && risk != "R2") {
		writeErr(w, 400, "invalid_request", "请填写产品名称或代码，并选择风险等级")
		return
	}
	select {
	case marketSlots <- struct{}{}:
		defer func() { <-marketSlots }()
	default:
		writeErr(w, 503, "catalog_busy", "产品查询繁忙，请稍后重试")
		return
	}

	data, err := readCmbCatalogPage(r.Context(), keyword, risk, 1)
	if err != nil {
		writeErr(w, 502, "catalog_unavailable", "招行产品查询暂时不可用，请稍后重试")
		return
	}
	items := []cmbCatalogProduct{}
	for _, item := range data.Products {
		if item.matches(risk) {
			items = append(items, item)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"items": items, "partial": data.Total > len(data.Products)})
}

const cmbCatalogPageSize = 50

type cmbCatalogPage struct {
	Total    int                 `json:"totalSize"`
	Products []cmbCatalogProduct `json:"list"`
}

func (item cmbCatalogProduct) matches(risk string) bool {
	return item.eligible(risk) && matchesCmbFixedBasis(item.Basis)
}

func (item cmbCatalogProduct) eligible(risk string) bool {
	return item.Currency == "10" && item.Public == "A" && item.Status == 1 &&
		item.Risk == risk && wealthCode.MatchString(item.Code)
}

func readCmbCatalogPage(ctx context.Context, keyword, risk string, page int) (cmbCatalogPage, error) {
	const origin = "https://finprod.paas.cmbchina.com"
	const appID = "FinProd"
	// This identifier is published by the bank's anonymous catalog web client.
	clientKey, _ := base64.StdEncoding.DecodeString("WEJJTEVXTjJoMURKQUNpRg==")
	block, _ := sm4.NewCipher(clientKey)
	stamp := fmt.Sprint(time.Now().UnixMilli())
	message := []byte(appID + "|" + stamp)
	padding := block.BlockSize() - len(message)%block.BlockSize()
	message = append(message, bytes.Repeat([]byte{byte(padding)}, padding)...)
	for i := 0; i < len(message); i += block.BlockSize() {
		block.Encrypt(message[i:], message[i:])
	}
	payload, _ := json.Marshal(map[string]any{
		"keyWords": keyword, "type": "PN", "isOwn": "A", "isPublic": "A", "status": "1",
		"pageNO": page, "pageSize": cmbCatalogPageSize, "crossFinance": "Z", "riskLevel": risk, "obligate": "",
	})
	var response struct {
		Code string          `json:"code"`
		Data *cmbCatalogPage `json:"data"`
	}
	var requestID [16]byte
	if _, err := rand.Read(requestID[:]); err != nil {
		return cmbCatalogPage{}, err
	}
	err := readNAV(ctx, http.MethodPost, origin+"/api/prod/queryProdList", string(payload), "application/json", origin+"/", map[string]string{
		"X-B3-BusinessId": fmt.Sprintf("%x-%x-%x-%x-%x", requestID[:4], requestID[4:6], requestID[6:8], requestID[8:10], requestID[10:]),
		"appId":           appID, "timespan": stamp, "signature": base64.StdEncoding.EncodeToString(message),
	}, &response)
	if err != nil || response.Code != "SUC0000" || response.Data == nil ||
		response.Data.Total < len(response.Data.Products) ||
		(response.Data.Total > 0 && len(response.Data.Products) == 0) {
		return cmbCatalogPage{}, fmt.Errorf("CMB catalog page %d: response code %q, request error %v", page, response.Code, err)
	}
	for i := range response.Data.Products {
		response.Data.Products[i].readDisclosedMetrics()
	}
	return *response.Data, nil
}

func percentBasisPoints(value string) (int, bool) {
	value = strings.TrimSpace(value)
	if !cmbPercentNumber.MatchString(value) {
		return 0, false
	}
	n, err := strconv.ParseFloat(value, 64)
	return int(math.Round(n * 100)), err == nil
}

func (item *cmbCatalogProduct) readDisclosedMetrics() {
	for _, match := range cmbHoldDays.FindAllStringSubmatch(item.Name, -1) {
		n, _ := strconv.Atoi(match[1] + match[2])
		if item.HoldDays != nil && *item.HoldDays != n {
			item.HoldDays = nil
			break
		}
		item.HoldDays = &n
	}

	if item.Performance != nil {
		underlying := strings.TrimSpace(item.UnderlyingCode)
		if underlying != "" {
			seen := map[string]cmbPeriodReturn{}
			conflict := map[string]bool{}
			for _, period := range item.Performance.Periods {
				if strings.TrimSpace(period.Code) != underlying {
					continue
				}
				n, ok := percentBasisPoints(period.Annual)
				if !ok || n == -10000 {
					continue
				}
				typ := strings.TrimSpace(period.Type)
				if conflict[typ] {
					continue
				}
				entry := cmbPeriodReturn{AnnualBP: n}
				if start, err := time.Parse("20060102", strings.TrimSpace(period.StartDate)); err == nil {
					entry.StartDate = start.Format(time.DateOnly)
				}
				if prev, exists := seen[typ]; exists && prev.AnnualBP != n {
					delete(seen, typ)
					conflict[typ] = true
					continue
				}
				seen[typ] = entry
			}
			for _, spec := range cmbPeriodOrder {
				entry, ok := seen[spec.code]
				if !ok {
					continue
				}
				entry.Key = spec.key
				entry.Label = spec.label
				item.PeriodReturns = append(item.PeriodReturns, entry)
				if spec.code == "D" {
					v := entry.AnnualBP
					item.YearReturnBP = &v
				}
			}
		}
	}
	item.Performance = nil
	item.UnderlyingCode = ""
	day, err := time.Parse("2006年1月2日", strings.TrimSpace(item.PerformanceDate))
	item.PerformanceDate = ""
	if (item.YearReturnBP != nil || len(item.PeriodReturns) > 0) && err == nil {
		item.PerformanceDate = day.Format(time.DateOnly)
	}
}

func fixedCmbBasisRange(basis string) (int, int, bool) {
	parts := cmbFixedBasis.FindStringSubmatch(strings.TrimSpace(basis))
	if parts == nil {
		return 0, 0, false
	}
	lower, ok := percentBasisPoints(parts[1])
	if !ok {
		return 0, 0, false
	}
	upper := lower
	if parts[2] != "" {
		upper, ok = percentBasisPoints(parts[2])
	}
	return lower, upper, ok && lower <= upper
}

func matchesCmbFixedBasis(basis string) bool {
	lower, upper, ok := fixedCmbBasisRange(basis)
	return ok && lower >= 250 && upper <= 400
}
