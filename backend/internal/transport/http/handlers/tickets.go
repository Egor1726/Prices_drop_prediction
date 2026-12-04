package handlers

import (
	"net/http"
	"strconv"

	"github.com/KiRy6A/Prices_drop_prediction/internal/service"
	"github.com/gin-gonic/gin"
)

type TicketsHandler struct {
	tickets *service.TicketService
}

func NewTicketsHandler(tickets *service.TicketService) *TicketsHandler {
	return &TicketsHandler{tickets: tickets}
}

type createRouteRequest struct {
	Origin      string `json:"origin"`
	Destination string `json:"destination"`
}

type refreshPredictionRequest struct {
	DepartDate  string `json:"depart_date"`
	Stops       *int16 `json:"stops"`
	HorizonDays int    `json:"horizon_days"`
}

func (h *TicketsHandler) ListAirports(c *gin.Context) {
	airports, err := h.tickets.ListAirports(c.Request.Context())
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"airports": airports})
}

func (h *TicketsHandler) List(c *gin.Context) {
	items, err := h.tickets.ListTickets(c.Request.Context())
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"tickets":              items,
		"count":                len(items),
		"max_analyzed_flights": h.tickets.MaxAnalyzedFlights(),
	})
}

func (h *TicketsHandler) Create(c *gin.Context) {
	var req createRouteRequest
	if !bindStrictJSON(c, &req) {
		return
	}

	route, err := h.tickets.CreateRoute(c.Request.Context(), service.CreateRouteInput{
		Origin:      req.Origin,
		Destination: req.Destination,
	})
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"route": route})
}

func (h *TicketsHandler) GetByID(c *gin.Context) {
	routeID, ok := parsePositiveIntParam(c, "id")
	if !ok {
		return
	}

	historyLimit := 60
	if raw := c.Query("history_limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			historyLimit = parsed
		}
	}

	var stops *int16
	if raw := c.Query("stops"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 10 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid stops query param"})
			return
		}
		v := int16(parsed)
		stops = &v
	}

	var horizonDays *int
	if raw := c.Query("horizon_days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 365 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid horizon_days query param"})
			return
		}
		horizonDays = &parsed
	}

	details, err := h.tickets.GetTicketDetails(c.Request.Context(), routeID, c.Query("depart_date"), stops, horizonDays, historyLimit)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, details)
}

func (h *TicketsHandler) Delete(c *gin.Context) {
	routeID, ok := parsePositiveIntParam(c, "id")
	if !ok {
		return
	}
	if err := h.tickets.DeactivateRoute(c.Request.Context(), routeID); err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deactivated"})
}

func (h *TicketsHandler) RefreshPrediction(c *gin.Context) {
	routeID, ok := parsePositiveIntParam(c, "id")
	if !ok {
		return
	}
	var req refreshPredictionRequest
	if !bindOptionalStrictJSON(c, &req) {
		return
	}
	horizonDays := req.HorizonDays
	if horizonDays == 0 {
		if raw := c.Query("horizon_days"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 365 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid horizon_days query param"})
				return
			}
			horizonDays = parsed
		}
	}
	departDate := req.DepartDate
	if departDate == "" {
		departDate = c.Query("depart_date")
	}
	stops := req.Stops
	if stops == nil {
		if raw := c.Query("stops"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 || parsed > 10 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid stops query param"})
				return
			}
			v := int16(parsed)
			stops = &v
		}
	}
	pred, err := h.tickets.RefreshPrediction(c.Request.Context(), service.RefreshPredictionInput{
		RouteID:     routeID,
		DepartDate:  departDate,
		Stops:       stops,
		HorizonDays: horizonDays,
	})
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"prediction": pred})
}

// AvailableDates lists the future departure dates of a route with their cheapest current offer.
func (h *TicketsHandler) AvailableDates(c *gin.Context) {
	routeID, ok := parsePositiveIntParam(c, "id")
	if !ok {
		return
	}
	dates, err := h.tickets.ListAvailableDates(c.Request.Context(), routeID)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"route_id":         routeID,
		"dates":            dates,
		"allowed_horizons": h.tickets.AllowedHorizons(),
	})
}
