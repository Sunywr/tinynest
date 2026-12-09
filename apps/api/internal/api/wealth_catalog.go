package api

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/emmansun/gmsm/sm4"
)

var cmbFixedBasis = regexp.MustCompile(`^([0-9]+(?:\.[0-9]{1,2})?)\s*%(?:\s*[-–~～]\s*([0-9]+(?:\.[0-9]{1,2})?)\s*%)?$`)

type cmbCatalogProduct struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Issuer   string `json:"orgName"`
	Risk     string `json:"risk"`
	Basis    string `json:"zbasPrf"`
	Minimum  string `json:"buynfq"`
	Currency string `json:"ccynbr"`
	Public   string `json:"pubPrv"`
	Status   int    `json:"prdsts"`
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
		"pageNO": 1, "pageSize": 50, "crossFinance": "Z", "riskLevel": risk, "obligate": "",
	})
	var response struct {
		Code string `json:"code"`
		Data *struct {
			Total    int                 `json:"totalSize"`
			Products []cmbCatalogProduct `json:"list"`
		} `json:"data"`
	}
	var requestID [16]byte
	if _, err := rand.Read(requestID[:]); err != nil {
		writeErr(w, 500, "catalog_unavailable", "暂时无法发起招行产品查询")
		return
	}
	err := readNAV(r.Context(), http.MethodPost, origin+"/api/prod/queryProdList", string(payload), "application/json", origin+"/", map[string]string{
		"X-B3-BusinessId": fmt.Sprintf("%x-%x-%x-%x-%x", requestID[:4], requestID[4:6], requestID[6:8], requestID[8:10], requestID[10:]),
		"appId":           appID, "timespan": stamp, "signature": base64.StdEncoding.EncodeToString(message),
	}, &response)
	if err != nil || response.Code != "SUC0000" || response.Data == nil ||
		response.Data.Total < len(response.Data.Products) ||
		(response.Data.Total > 0 && len(response.Data.Products) == 0) {
		writeErr(w, 502, "catalog_unavailable", "招行产品查询暂时不可用，请稍后重试")
		return
	}

	items := []cmbCatalogProduct{}
	for _, item := range response.Data.Products {
		if item.Currency == "10" && item.Public == "A" && item.Status == 1 &&
			item.Risk == risk && wealthCode.MatchString(item.Code) && matchesCmbFixedBasis(item.Basis) {
			items = append(items, item)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{
		"items": items, "partial": response.Data.Total > len(response.Data.Products),
	})
}

func matchesCmbFixedBasis(basis string) bool {
	parts := cmbFixedBasis.FindStringSubmatch(strings.TrimSpace(basis))
	if parts == nil {
		return false
	}
	lower, err := json.Number(parts[1]).Float64()
	if err != nil {
		return false
	}
	upper := lower
	if parts[2] != "" {
		upper, err = json.Number(parts[2]).Float64()
	}
	return err == nil && lower >= 2.5 && upper >= lower && upper <= 4
}
