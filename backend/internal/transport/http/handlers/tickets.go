package handlers

import (
	"net/http"
	"strconv"
	"time"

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

type addSnapshotRequest struct {
	DepartDate   string     `json:"depart_date"`
	ReturnDate   *string    `json:"return_date"`
	Stops        int16      `json:"stops"`
	Price        float64    `json:"price"`
	Currency     string     `json:"currency"`
	Market       string     `json:"market"`
	Airline      string     `json:"airline"`
	FlightNumber string     `json:"flight_number"`
	DepartureAt  *time.Time `json:"departure_at"`
	DurationMin  *int       `json:"duration_min"`
	Link         string     `json:"link"`
	Source       string     `json:"source"`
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

	details, err := h.tickets.GetTicketDetails(c.Request.Context(), routeID, c.Query("depart_date"), stops, historyLimit)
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
	pred, err := h.tickets.RefreshPrediction(c.Request.Context(), routeID)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"prediction": pred})
}

func (h *TicketsHandler) AddSnapshot(c *gin.Context) {
	routeID, ok := parsePositiveIntParam(c, "id")
	if !ok {
		return
	}
	var req addSnapshotRequest
	if !bindStrictJSON(c, &req) {
		return
	}
	snap, err := h.tickets.RecordPriceSnapshot(c.Request.Context(), service.RecordSnapshotInput{
		RouteID:      routeID,
		DepartDate:   req.DepartDate,
		ReturnDate:   req.ReturnDate,
		Stops:        req.Stops,
		Price:        req.Price,
		Currency:     req.Currency,
		Market:       req.Market,
		Airline:      req.Airline,
		FlightNumber: req.FlightNumber,
		DepartureAt:  req.DepartureAt,
		DurationMin:  req.DurationMin,
		Link:         req.Link,
		Source:       req.Source,
	})
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"snapshot": snap})
}
