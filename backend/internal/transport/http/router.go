package http

import (
	"log/slog"

	"github.com/KiRy6A/Prices_drop_prediction/internal/config"
	"github.com/KiRy6A/Prices_drop_prediction/internal/security"
	"github.com/KiRy6A/Prices_drop_prediction/internal/transport/http/handlers"
	"github.com/KiRy6A/Prices_drop_prediction/internal/transport/http/middleware"
	"github.com/gin-gonic/gin"
)

type RouterDeps struct {
	Config     config.Config
	Logger     *slog.Logger
	JWTManager *security.TokenManager
	Health     *handlers.HealthHandler
	Auth       *handlers.AuthHandler
	Account    *handlers.AccountHandler
	Tickets    *handlers.TicketsHandler
	Alerts     *handlers.AlertsHandler
	InternalML *handlers.InternalMLHandler
}

// NewRouter builds a hardened Gin engine with rate limiting, CORS, and JWT auth.
func NewRouter(deps RouterDeps) (*gin.Engine, error) {
	if deps.Config.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.New()
	if err := router.SetTrustedProxies(deps.Config.TrustedProxies); err != nil {
		return nil, err
	}

	authLimiter := middleware.NewRateLimiter(deps.Config.AuthRateLimitRPS, deps.Config.AuthRateLimitBurst)
	apiLimiter := middleware.NewRateLimiter(deps.Config.APIRateLimitRPS, deps.Config.APIRateLimitBurst)

	router.Use(
		middleware.RequestID(),
		middleware.JSONRecovery(deps.Logger),
		middleware.StructuredLogger(deps.Logger),
		middleware.SecurityHeaders(),
		middleware.CORS(deps.Config.AllowedOrigins),
		middleware.MaxBodySize(deps.Config.MaxBodyBytes),
	)

	router.GET("/healthz", deps.Health.Liveness)
	router.GET("/readyz", deps.Health.Readiness)

	v1 := router.Group("/api/v1")
	{
		auth := v1.Group("/auth")
		auth.Use(authLimiter.Middleware())
		{
			auth.POST("/register", deps.Auth.Register)
			auth.POST("/login", deps.Auth.Login)
			auth.POST("/refresh", deps.Auth.Refresh)
			auth.POST("/logout", deps.Auth.Logout)
		}

		protected := v1.Group("")
		protected.Use(apiLimiter.Middleware(), middleware.RequireAuth(deps.JWTManager))
		{
			protected.GET("/airports", deps.Tickets.ListAirports)

			account := protected.Group("/account")
			{
				account.GET("", deps.Account.GetProfile)
				account.PATCH("", deps.Account.UpdateProfile)
				account.POST("/password", deps.Account.ChangePassword)
			}

			tickets := protected.Group("/tickets")
			{
				tickets.GET("", deps.Tickets.List)
				tickets.POST("", deps.Tickets.Create)
				tickets.GET("/:id", deps.Tickets.GetByID)
				tickets.DELETE("/:id", deps.Tickets.Delete)
				tickets.GET("/:id/available-dates", deps.Tickets.AvailableDates)
				tickets.POST("/:id/prediction/refresh", deps.Tickets.RefreshPrediction)
			}

			alerts := protected.Group("/alerts")
			{
				alerts.GET("", deps.Alerts.List)
				alerts.PUT("/:route_id", deps.Alerts.Upsert)
				alerts.DELETE("/:route_id", deps.Alerts.Delete)
			}
		}

		internal := v1.Group("/internal")
		internal.Use(apiLimiter.Middleware(), middleware.RequireInternalAPIKey(deps.Config.InternalAPIKey))
		{
			internal.GET("/routes", deps.InternalML.ListActiveRoutes)
			internal.POST("/predictions", deps.InternalML.IngestPrediction)
			internal.POST("/snapshots", deps.InternalML.IngestSnapshot)
		}
	}

	return router, nil
}
