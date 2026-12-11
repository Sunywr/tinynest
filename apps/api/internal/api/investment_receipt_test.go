package api

import (
	"strings"
	"testing"
)

func TestParseInvestmentReceipt(t *testing.T) {
	tests := []struct {
		text string
		want investmentReceipt
	}{
		{"理财(120094\n\nA)\n赎回成功，赎回金额29,997.06元于12月08日到账\n赎回日期 2026-12-04\n确认份额 29,339.85份\n手 绩 费 0.00元\n到账日期 2026-12-08", investmentReceipt{Action: "sell", Code: "120094A", Amount: "29997.06", Quantity: "29339.85", Fee: "0.00", On: "2026-12-08"}},
		{"理财(134033A)\n赎回成功，赎回金额20,015.81元于12月09日到账\n确认份额\n\n19,760.89份\n手续费\n0.00元\n赎回资金到账\n\n2026-12-09", investmentReceipt{Action: "sell", Code: "134033A", Amount: "20015.81", Quantity: "19760.89", Fee: "0.00", On: "2026-12-09"}},
		{"基金交易详情\n26.32 元\n状态 成功\n币种 人民币\n确认份额 0.00\n确认费用 0.00\n确认日期 2026-12-09\n交易产品 华泰柏瑞中证红利低波ETF\n联接A\n委托类型 红利", investmentReceipt{Action: "dividend", Code: "007466", Name: "华泰柏瑞中证红利低波ETF联接A", Amount: "26.32", Fee: "0.00", On: "2026-12-09"}},
		{"理财(120094A)\n赎回申请\n赎回金额29,997.06元\n确认份额 29,339.85份\n手续费 0.00元\n到账日期 2026-12-08", investmentReceipt{}},
	}
	for _, test := range tests {
		got, ok := parseInvestmentReceipt(test.text)
		if ok != (test.want.Action != "") || got != test.want {
			t.Errorf("got %+v (%v), want %+v", got, ok, test.want)
		}
	}
}

func TestReceiptRejectsUnsupportedImages(t *testing.T) {
	for _, raw := range []string{
		"支付成功\n支付金额 28.00元\n支付时间 2026-12-09",
		"股票代码 600000\n成交状态 已成交\n交易方向 买入\n成交金额 1280.00元",
		"其他银行(654321A)\n赎回成功，赎回金额100.00元\n确认份额100.00份\n手续费0.00元\n到账日期2026-12-08",
		"招商银行\n其他理财(654321A)\n申购成功\n确认份额100.00份\n确认日期2026-12-09",
		"基金交易详情\n26.32元\n状态成功\n币种人民币\n确认份额0.00\n确认费用0.00\n确认日期2026-12-09\n交易产品其他基金\n委托类型红利",
	} {
		if got, ok := parseInvestmentReceipt(raw); ok || (got.Action == "dividend" && got.Name != "") {
			t.Errorf("unsupported image was accepted: %+v", got)
		}
	}
}

func TestParseStockBuyReceipt(t *testing.T) {
	raw := `当日 委托 详情

港股 红利

买 入

513530
委托日期
2026-12-11
委托数量3000
委托金额4381
委托状态
全部成区
成交价格
1.46
成交数量
3000
成交金额
4380`
	got, ok := parseStockBuyReceipt(raw)
	if !ok || got != (investmentReceipt{Action: "buy", Code: "513530", Name: "港股红利", On: "2026-12-11", Quantity: "3000", Amount: "4380.00"}) {
		t.Fatalf("unexpected receipt: %+v", got)
	}
	for _, invalid := range []string{strings.Replace(raw, "全部成区", "部分成交", 1), strings.Replace(raw, "买 入", "卖 出", 1), strings.Replace(raw, "4380", "4382", 1)} {
		if _, ok := parseStockBuyReceipt(invalid); ok {
			t.Fatal("accepted an invalid trade")
		}
	}
}
