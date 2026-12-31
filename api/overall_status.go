package api

import (
	"encoding/json"

	"github.com/TwiN/gatus/v5/config"
	"github.com/TwiN/gatus/v5/config/endpoint"
	"github.com/TwiN/gatus/v5/config/suite"
	"github.com/TwiN/gatus/v5/storage/store"
	"github.com/TwiN/gatus/v5/storage/store/common/paging"
	"github.com/TwiN/logr"
	"github.com/gofiber/fiber/v2"
)

const (
	overallStatusOperational   = "operational"
	overallStatusPartialOutage = "partial-outage"
	overallStatusMajorOutage   = "major-outage"
	overallStatusUnknown       = "unknown"
	overallStatusCacheKey      = "overall-status"
)

type overallStatusResponse struct {
	Status string `json:"status"`
}

// OverallStatus returns the health of all configured endpoints and suites.
func OverallStatus(cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if value, exists := cache.Get(overallStatusCacheKey); exists {
			c.Set("Content-Type", "application/json")
			return c.Status(fiber.StatusOK).Send(value.([]byte))
		}

		endpointStatuses, err := store.Get().GetAllEndpointStatuses(paging.NewEndpointStatusParams().WithResults(1, 1))
		if err != nil {
			logr.Errorf("[api.OverallStatus] Failed to retrieve endpoint statuses: %s", err.Error())
			return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
		}

		if remoteStatuses, err := getEndpointStatusesFromRemoteInstances(cfg.Remote); err != nil {
			logr.Errorf("[api.OverallStatus] Silently failed to retrieve endpoint statuses from remote: %s", err.Error())
		} else {
			endpointStatuses = append(endpointStatuses, remoteStatuses...)
		}

		suiteStatuses, err := store.Get().GetAllSuiteStatuses(paging.NewSuiteStatusParams().WithPagination(1, 1))
		if err != nil {
			logr.Errorf("[api.OverallStatus] Failed to retrieve suite statuses: %s", err.Error())
			return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
		}
		if len(suiteStatuses) == 0 {
			for _, configuredSuite := range cfg.Suites {
				if configuredSuite.IsEnabled() {
					suiteStatuses = append(suiteStatuses, suite.NewStatus(configuredSuite))
				}
			}
		}

		data, err := json.Marshal(overallStatusResponse{
			Status: calculateOverallStatus(endpointStatuses, suiteStatuses),
		})
		if err != nil {
			logr.Errorf("[api.OverallStatus] Unable to marshal overall status: %s", err.Error())
			return c.Status(fiber.StatusInternalServerError).SendString("unable to marshal overall status")
		}
		cache.SetWithTTL(overallStatusCacheKey, data, cacheTTL)
		c.Set("Content-Type", "application/json")
		return c.Status(fiber.StatusOK).Send(data)
	}
}

func calculateOverallStatus(endpointStatuses []*endpoint.Status, suiteStatuses []*suite.Status) string {
	serviceCount := len(endpointStatuses) + len(suiteStatuses)
	if serviceCount == 0 {
		return overallStatusUnknown
	}

	healthyCount := 0
	downCount := 0
	for _, status := range endpointStatuses {
		if status == nil || len(status.Results) == 0 || status.Results[len(status.Results)-1] == nil {
			continue
		}
		if status.Results[len(status.Results)-1].Success {
			healthyCount++
		} else {
			downCount++
		}
	}
	for _, status := range suiteStatuses {
		if status == nil || len(status.Results) == 0 || status.Results[len(status.Results)-1] == nil {
			continue
		}
		if status.Results[len(status.Results)-1].Success {
			healthyCount++
		} else {
			downCount++
		}
	}

	if downCount > 0 {
		if downCount == serviceCount {
			return overallStatusMajorOutage
		}
		return overallStatusPartialOutage
	}
	if healthyCount == serviceCount {
		return overallStatusOperational
	}
	return overallStatusUnknown
}
