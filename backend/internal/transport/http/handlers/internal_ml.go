package handlers

import (
	"net/http"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/KiRy6A/Prices_drop_prediction/internal/service"
	"github.com/gin-gonic/gin"
)

type InternalMLHandler struct {
	tickets *service.TicketService
}

func NewInternalMLHandler(tickets *service.TicketService) *InternalMLHandler {
	return &InternalMLHandler{tickets: tickets}
}

type ingestPredictionRequest struct {
	RouteID     int     `json:"route_id"`
	DepartDate  string  `json:"depart_date"`
	Stops       int16   `json:"stops"`
	PriceNow    float64 `json:"price_now"`
	HorizonDays int     `json:"horizon_days"`
	PDrop       float64 `json:"p_drop"`
	ModelName   string  `json:"model_name"`
}

type ingestSnapshotRequest struct {
	RouteID      int        `json:"route_id"`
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

func (h *InternalMLHandler) IngestPrediction(c *gin.Context) {
	var req ingestPredictionRequest
	if !bindStrictJSON(c, &req) {
		return
	}
	if req.RouteID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid route_id"})
		return
	}

	pred, err := h.tickets.IngestPrediction(c.Request.Context(), service.IngestPredictionInput{
		RouteID:     req.RouteID,
		DepartDate:  req.DepartDate,
		Stops:       req.Stops,
		PriceNow:    req.PriceNow,
		HorizonDays: req.HorizonDays,
		PDrop:       req.PDrop,
		ModelName:   req.ModelName,
	})
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"prediction": pred})
}

func (h *InternalMLHandler) IngestSnapshot(c *gin.Context) {
	var req ingestSnapshotRequest
	if !bindStrictJSON(c, &req) {
		return
	}
	if req.RouteID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid route_id"})
		return
	}
	source := req.Source
	if source == "" {
		source = "scraper"
	}

	snap, err := h.tickets.RecordPriceSnapshot(c.Request.Context(), service.RecordSnapshotInput{
		RouteID:      req.RouteID,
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
		Source:       source,
	})
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"snapshot": snap})
}

func (h *InternalMLHandler) ListActiveRoutes(c *gin.Context) {
	items, err := h.tickets.ListTickets(c.Request.Context())
	if err != nil {
		respondDomainError(c, err)
		return
	}
	routes := make([]domain.TrackedRoute, 0, len(items))
	for _, item := range items {
		routes = append(routes, item.Route)
	}
	c.JSON(http.StatusOK, gin.H{
		"routes": routes,
		"count":  len(routes),
	})
}
