package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TwiN/gatus/v5/config"
	"github.com/TwiN/gatus/v5/config/endpoint"
	"github.com/TwiN/gatus/v5/config/suite"
	"github.com/TwiN/gatus/v5/storage"
	"github.com/TwiN/gatus/v5/storage/store"
	"github.com/TwiN/gatus/v5/watchdog"
)

func TestCalculateOverallStatus(t *testing.T) {
	tests := []struct {
		name             string
		endpointStatuses []*endpoint.Status
		suiteStatuses    []*suite.Status
		expected         string
	}{
		{
			name: "all endpoints and suites are healthy",
			endpointStatuses: []*endpoint.Status{
				{Results: []*endpoint.Result{{Success: true}}},
			},
			suiteStatuses: []*suite.Status{
				{Results: []*suite.Result{{Success: true}}},
			},
			expected: overallStatusOperational,
		},
		{
			name: "one service is down",
			endpointStatuses: []*endpoint.Status{
				{Results: []*endpoint.Result{{Success: true}}},
				{Results: []*endpoint.Result{{Success: false}}},
			},
			expected: overallStatusPartialOutage,
		},
		{
			name: "all services are down",
			endpointStatuses: []*endpoint.Status{
				{Results: []*endpoint.Result{{Success: false}}},
			},
			suiteStatuses: []*suite.Status{
				{Results: []*suite.Result{{Success: false}}},
			},
			expected: overallStatusMajorOutage,
		},
		{
			name:     "no configured services",
			expected: overallStatusUnknown,
		},
		{
			name: "services without results are unknown",
			endpointStatuses: []*endpoint.Status{
				{Results: []*endpoint.Result{}},
			},
			expected: overallStatusUnknown,
		},
		{
			name: "a down service and a service without results are partial outage",
			endpointStatuses: []*endpoint.Status{
				{Results: []*endpoint.Result{{Success: false}}},
				{Results: []*endpoint.Result{}},
			},
			expected: overallStatusPartialOutage,
		},
		{
			name: "latest result determines service health",
			endpointStatuses: []*endpoint.Status{
				{Results: []*endpoint.Result{{Success: true}, {Success: false}}},
				{Results: []*endpoint.Result{{Success: true}}},
			},
			expected: overallStatusPartialOutage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if actual := calculateOverallStatus(tt.endpointStatuses, tt.suiteStatuses); actual != tt.expected {
				t.Errorf("calculateOverallStatus() = %q, want %q", actual, tt.expected)
			}
		})
	}
}

func TestOverallStatusEndpoint(t *testing.T) {
	cache.Delete(overallStatusCacheKey)
	t.Cleanup(func() {
		cache.Delete(overallStatusCacheKey)
	})
	defer store.Get().Clear()
	cfg := &config.Config{
		Metrics: true,
		Endpoints: []*endpoint.Endpoint{
			{Name: "healthy", Group: "test"},
		},
		Storage: &storage.Config{
			MaximumNumberOfResults: storage.DefaultMaximumNumberOfResults,
			MaximumNumberOfEvents:  storage.DefaultMaximumNumberOfEvents,
		},
	}
	watchdog.UpdateEndpointStatus(cfg.Endpoints[0], &endpoint.Result{Success: true, Timestamp: time.Now()})

	router := New(cfg).Router()
	response, err := router.Test(httptest.NewRequest(http.MethodGet, "/api/v1/overall-status", http.NoBody))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("GET /api/v1/overall-status returned %d, want %d", response.StatusCode, http.StatusOK)
	}

	var body overallStatusResponse
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if body.Status != overallStatusOperational {
		t.Errorf("overall status = %q, want %q", body.Status, overallStatusOperational)
	}

	watchdog.UpdateEndpointStatus(cfg.Endpoints[0], &endpoint.Result{Success: false, Timestamp: time.Now()})
	cachedResponse, err := router.Test(httptest.NewRequest(http.MethodGet, "/api/v1/overall-status", http.NoBody))
	if err != nil {
		t.Fatal(err)
	}
	defer cachedResponse.Body.Close()
	if cachedResponse.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/overall-status returned %d, want %d", cachedResponse.StatusCode, http.StatusOK)
	}
	if err := json.NewDecoder(cachedResponse.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Status != overallStatusOperational {
		t.Errorf("cached overall status = %q, want %q", body.Status, overallStatusOperational)
	}
}
