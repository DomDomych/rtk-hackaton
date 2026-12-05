package platform

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"rtk-hackaton/assistant-api/internal/assistant"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSeasonalPurchaseReadsForecast(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/forecast/purchase-plan" || r.URL.Query().Get("warehouseId") != "default" ||
			r.URL.Query().Get("from") != "2026-12" || r.URL.Query().Get("months") != "3" ||
			r.URL.Query().Get("safetyPercent") != "15" || r.URL.Query().Get("leadTimeDays") != "14" {
			t.Errorf("unexpected forecast request: %s", r.URL.String())
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"historySource":"actual","warnings":[],"rows":[{"sku":"ONT","name":"Терминал","recommendedPurchase":121,"earlyPurchase":20,"quality":"full"}]}`))}, nil
	})}
	action, _ := assistant.Find("plan_seasonal_purchase")
	result, err := (Backend{Client: client, Forecast: "http://forecast-api:8080"}).Read(context.Background(), action,
		assistant.Draft{Values: map[string]string{"warehouse": "default", "from": "2026-12", "months": "3", "safetyPercent": "15", "leadTimeDays": "14"}}, assistant.Snapshot{})
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		PurchasePlan []struct {
			SKU                 string `json:"sku"`
			RecommendedPurchase int64  `json:"recommendedPurchase"`
		} `json:"purchasePlan"`
		HistorySource string `json:"historySource"`
	}
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.HistorySource != "actual" || len(data.PurchasePlan) != 1 || data.PurchasePlan[0].SKU != "ONT" || data.PurchasePlan[0].RecommendedPurchase != 121 {
		t.Fatalf("unexpected result: %+v", data)
	}
}

func TestSeasonalPurchaseRejectsInvalidOptions(t *testing.T) {
	action, _ := assistant.Find("plan_seasonal_purchase")
	_, err := (Backend{}).Read(context.Background(), action,
		assistant.Draft{Values: map[string]string{"warehouse": "default", "from": "2026-12", "months": "12", "safetyPercent": "15"}}, assistant.Snapshot{})
	if err == nil {
		t.Fatal("invalid horizon was accepted")
	}
}
