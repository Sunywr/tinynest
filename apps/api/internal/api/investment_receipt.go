package api

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type investmentReceipt struct {
	Action      string `json:"action"`
	AccountKind string `json:"account_kind,omitempty"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Amount      string `json:"amount"`
	Quantity    string `json:"quantity"`
	Fee         string `json:"fee"`
	On          string `json:"on"`
}

var receiptSpace = regexp.MustCompile(`[\t \r　]+`)
var receiptMoney = `((?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)\.[0-9]{2})`
var receiptDate = `([0-9]{4}-[0-9]{2}-[0-9]{2})`
var receiptMisreadGrouping = regexp.MustCompile(`([0-9]{1,3})\.([0-9]{3}\.[0-9]{2})([^0-9.]|$)`)
var receiptExactMoney = regexp.MustCompile("^" + receiptMoney + "$")
var receiptOCRSlot = make(chan struct{}, 1)

func parseInvestmentReceipt(raw string) (investmentReceipt, bool) {
	text := strings.NewReplacer("（", "(", "）", ")", "，", ",", "。", ".", "－", "-", "−", "-").Replace(raw)
	text = receiptSpace.ReplaceAllString(text, "")
	text = receiptMisreadGrouping.ReplaceAllString(text, "${1},${2}${3}")
	capture := func(pattern string) string {
		found := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(found) != 2 {
			return ""
		}
		return strings.ReplaceAll(found[1], ",", "")
	}
	var out investmentReceipt
	switch {
	case strings.Contains(text, "赎回成功"):
		out.Action = "sell"
		out.Code = capture(`\(([0-9]{6}\n*[A-Z])\)`)
		out.Code = strings.ReplaceAll(out.Code, "\n", "")
		out.Amount = capture(`(?:到账金额|赎回金额)\s*` + receiptMoney + `元`)
		out.Quantity = capture(`确认份额\s*` + receiptMoney + `份`)
		out.On = capture(`(?:到账日期|赎回资金到账)\s*` + receiptDate)
		out.Fee = capture(`手[续绩]费\s*` + receiptMoney + `元`)
		if (out.Code != "120094A" && out.Code != "134033A" && !strings.Contains(text, "招银理财") && !strings.Contains(text, "招商银行")) || out.Code == "" || out.Quantity == "" {
			return out, false
		}
	case strings.Contains(text, "基金交易详情") && regexp.MustCompile(`状态\s*成功`).MatchString(text) && regexp.MustCompile(`委托类型\s*红利`).MatchString(text):
		out.Action = "dividend"
		out.Name = capture(`交易产品\s*([^\n]+(?:\s+联接[A-Z])?)`)
		out.Name = strings.ReplaceAll(out.Name, "\n", "")
		// The bank prints the full fund name, while holdings may use a custom name.
		if strings.EqualFold(out.Name, "华泰柏瑞中证红利低波ETF联接A") {
			out.Code = "007466"
		}
		out.Amount = capture(`(?:^|\n)` + receiptMoney + `元(?:\n|$)`)
		out.On = capture(`确认日期\s*` + receiptDate)
		out.Fee = capture(`确认费用\s*` + receiptMoney)
		if out.Code == "" || out.Fee != "0.00" || capture(`确认份额\s*`+receiptMoney) != "0.00" || !strings.Contains(text, "人民币") {
			return investmentReceipt{}, false
		}
	}
	return out, out.Amount != "" && out.Fee != "" && validDate(out.On)
}

// Shanghai Securities' order detail lists the executed values below the order status.
func parseStockBuyReceipt(raw string) (investmentReceipt, bool) {
	text := receiptSpace.ReplaceAllString(raw, "")
	capture := func(pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(m) != 2 {
			return ""
		}
		return m[1]
	}
	name := capture(`当日委托详情\s*([^\n0-9]{2,24}?)\s*买入\s*[0-9]{6}\s*委托日期`)
	code := capture(`买入\s*([0-9]{6})\s*委托日期`)
	on := capture(`委托日期\s*` + receiptDate)
	price := capture(`成交价格\s*([0-9]+(?:\.[0-9]{1,4})?)\s*(?:\n|$)`)
	qty := capture(`成交数量\s*([1-9][0-9]{0,8})\s*(?:\n|$)`)
	amount := capture(`成交金额\s*([0-9]+(?:\.[0-9]{1,2})?)\s*(?:\n|$)`)
	ordered := capture(`委托数量\s*([1-9][0-9]{0,8})\s*(?:
|$)`)
	if name == "" || code == "" || qty != ordered || !validDate(on) || !regexp.MustCompile(`委托状态\s*全部成[交区]\s*成交价格`).MatchString(text) {
		return investmentReceipt{}, false
	}
	p, pOK := new(big.Rat).SetString(price)
	q, qOK := new(big.Rat).SetString(qty)
	total, totalOK := new(big.Rat).SetString(amount)
	if !pOK || !qOK || !totalOK || total.Sign() <= 0 || new(big.Rat).Mul(p, q).FloatString(2) != total.FloatString(2) {
		return investmentReceipt{}, false
	}
	return investmentReceipt{Action: "buy", AccountKind: "security", Code: code, Name: strings.TrimSpace(name), On: on, Quantity: qty, Amount: total.FloatString(2)}, true
}

// Shanghai Securities' historical settlement detail lists cash dividends with a 红利 badge.
func parseStockDividendReceipt(raw string) (investmentReceipt, bool) {
	text := receiptSpace.ReplaceAllString(raw, "")
	capture := func(pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if len(m) != 2 {
			return ""
		}
		return m[1]
	}
	name := capture(`历史交割详情\s*([^\n0-9]{2,24}?)\s*红利\s*[0-9]{6}\s*成交日期`)
	code := capture(`红利\s*([0-9]{6})\s*成交日期`)
	rawOn := capture(`成交日期\s*([0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{8})\s*(?:\n|$)`)
	on := rawOn
	if len(on) == 8 {
		on = on[0:4] + "-" + on[4:6] + "-" + on[6:8]
	}
	price := capture(`成交价格\s*([0-9]+(?:\.[0-9]{1,6})?)\s*(?:\n|$)`)
	qty := capture(`成交数量\s*([1-9][0-9]{0,8})\s*(?:\n|$)`)
	amount := strings.ReplaceAll(capture(`成交.?金额\s*([0-9][0-9,]*(?:\.[0-9]{1,2})?)\s*(?:\n|$)`), ",", "")
	if name == "" || code == "" || !validDate(on) || !strings.Contains(text, "佣金") || !strings.Contains(text, "印花税") || !strings.Contains(text, "过户费") {
		return investmentReceipt{}, false
	}
	p, pOK := new(big.Rat).SetString(price)
	q, qOK := new(big.Rat).SetString(qty)
	total, totalOK := new(big.Rat).SetString(amount)
	if !pOK || !qOK || !totalOK || p.Sign() <= 0 || total.Sign() <= 0 || new(big.Rat).Mul(p, q).FloatString(2) != total.FloatString(2) {
		return investmentReceipt{}, false
	}
	return investmentReceipt{
		Action:      "dividend",
		AccountKind: "security",
		Code:        code,
		Name:        strings.TrimSpace(name),
		On:          on,
		Amount:      total.FloatString(2),
		Fee:         "0.00",
	}, true
}

func (a *API) handleInvestmentReceipt(w http.ResponseWriter, r *http.Request) {
	select {
	case receiptOCRSlot <- struct{}{}:
		defer func() { <-receiptOCRSlot }()
	default:
		writeErr(w, 429, "ocr_busy", "正在识别另一张截图，请稍后重试")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		writeErr(w, 400, "invalid_image", "图片读取失败或超过 5 MB")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 12000000 {
		writeErr(w, 400, "invalid_image", "请选择不超过 1200 万像素的 JPEG 或 PNG 截图")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for _, mode := range []string{"6", "11"} {
		cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "-l", "chi_sim+eng", "--psm", mode)
		cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
		cmd.Stdin = bytes.NewReader(data)
		raw, err := cmd.Output()
		if err != nil {
			writeErr(w, 503, "ocr_unavailable", "截图识别暂不可用，请稍后重试")
			return
		}
		if stock, ok := parseStockBuyReceipt(string(raw)); ok {
			writeJSON(w, 200, stock)
			return
		}
		if stockDividend, ok := parseStockDividendReceipt(string(raw)); ok {
			writeJSON(w, 200, stockDividend)
			return
		}
		receipt, ok := parseInvestmentReceipt(string(raw))
		if !ok && receipt.Action == "dividend" && receipt.Name != "" && receipt.Fee == "0.00" && validDate(receipt.On) && receipt.Amount == "" {
			receipt.Amount = readDividendAmount(ctx, data)
			ok = receipt.Amount != ""
		}
		if ok {
			writeJSON(w, 200, receipt)
			return
		}
	}
	writeErr(w, 422, "ocr_unrecognized", "暂不支持识别此图片，请手动录入")
}

// The supported fund receipt places its large cash amount above 确认信息.
// Read the numeric part separately when the OCR engine joins the 元 glyph to the amount.
func readDividendAmount(ctx context.Context, data []byte) string {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if h < w*2 || h > w*3 {
		return ""
	}
	crop := image.Rect(w*22/100, h*17/100, w*58/100, h*21/100).Add(b.Min)
	region := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(region, region.Bounds(), img, crop.Min, draw.Src)
	var input bytes.Buffer
	if png.Encode(&input, region) != nil {
		return ""
	}
	cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "-l", "eng", "--psm", "7", "-c", "tessedit_char_whitelist=0123456789,.")
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
	cmd.Stdin = &input
	raw, err := cmd.Output()
	amount := strings.TrimSpace(string(raw))
	if err != nil || !receiptExactMoney.MatchString(amount) {
		return ""
	}
	return strings.ReplaceAll(amount, ",", "")
}
