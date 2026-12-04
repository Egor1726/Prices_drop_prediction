package handlers

import (
	"net/http"
	"strconv"

	"github.com/KiRy6A/Prices_drop_prediction/internal/service"
	"github.com/KiRy6A/Prices_drop_prediction/internal/transport/http/middleware"
	"github.com/gin-gonic/gin"
)

type AlertsHandler struct {
	alerts *service.AlertService
}

func NewAlertsHandler(alerts *service.AlertService) *AlertsHandler {
	return &AlertsHandler{alerts: alerts}
}

type upsertAlertRequest struct {
	DepartDate     string   `json:"depart_date"`
	HorizonDays    int      `json:"horizon_days"`
	TargetPrice    *float64 `json:"target_price"`
	MinProbability *float64 `json:"min_probability"`
	IsEnabled      *bool    `json:"is_enabled"`
}

func (h *AlertsHandler) List(c *gin.Context) {
	userID, ok := middleware.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	items, err := h.alerts.ListAlerts(c.Request.Context(), userID)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"alerts": items})
}

func (h *AlertsHandler) Upsert(c *gin.Context) {
	userID, ok := middleware.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	routeID, ok := parsePositiveIntParam(c, "route_id")
	if !ok {
		return
	}
	var req upsertAlertRequest
	if !bindStrictJSON(c, &req) {
		return
	}

	minProb := 0.70
	if req.MinProbability != nil {
		minProb = *req.MinProbability
	}
	enabled := true
	if req.IsEnabled != nil {
		enabled = *req.IsEnabled
	}

	alert, err := h.alerts.UpsertAlert(c.Request.Context(), service.UpsertAlertInput{
		UserID:         userID,
		RouteID:        routeID,
		DepartDate:     req.DepartDate,
		HorizonDays:    req.HorizonDays,
		TargetPrice:    req.TargetPrice,
		MinProbability: minProb,
		IsEnabled:      enabled,
	})
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"alert": alert})
}

func (h *AlertsHandler) Delete(c *gin.Context) {
	userID, ok := middleware.GetUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	routeID, ok := parsePositiveIntParam(c, "route_id")
	if !ok {
		return
	}
	horizonDays, err := strconv.Atoi(c.Query("horizon_days"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "horizon_days query param is required"})
		return
	}
	if err := h.alerts.DeleteAlert(c.Request.Context(), userID, routeID, c.Query("depart_date"), horizonDays); err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}
