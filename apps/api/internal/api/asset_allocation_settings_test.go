package api

import "testing"

func TestSharedAssetAllocation(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{})
	defer database.Close()
	defer ts.Close()
	const path = "/api/v1/asset-allocation"
	initial := c.mustOK("GET", path, nil)
	if initial["settings"] != nil || number(initial["revision"]) != 0 {
		t.Fatalf("unexpected initial settings: %v", initial)
	}
	input := map[string]any{"revision": 0, "settings": map[string]any{
		"targets": []int{50, 40, 5, 5}, "weights": [][]*int{{nil, nil, nil, nil}, {nil, nil}, {nil}, {nil}},
		"stockWeights": []*int{nil, nil, nil}, "threshold": 5,
		"assigned": map[string]string{"holding:test": "低风险固收"}, "other": []any{},
	}}
	c.mustOK("PUT", path, input)
	if status, _ := c.do("PUT", path, input); status != 409 {
		t.Fatalf("stale write status = %d", status)
	}
	got := c.mustOK("GET", path, nil)
	settings := got["settings"].(map[string]any)
	if number(got["revision"]) != 1 || settings["assigned"].(map[string]any)["holding:test"] != "低风险固收" {
		t.Fatalf("classification was not shared: %v", got)
	}
}
