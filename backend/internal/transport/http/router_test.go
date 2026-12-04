package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/config"
	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/KiRy6A/Prices_drop_prediction/internal/security"
	"github.com/KiRy6A/Prices_drop_prediction/internal/service"
	transport "github.com/KiRy6A/Prices_drop_prediction/internal/transport/http"
	"github.com/KiRy6A/Prices_drop_prediction/internal/transport/http/handlers"
	"github.com/google/uuid"
)

type memStore struct {
	mu          sync.Mutex
	usersByID   map[uuid.UUID]domain.User
	usersByMail map[string]uuid.UUID
	tokens      map[string]domain.RefreshToken
	airports    map[string]domain.Airport
	routes      map[int]domain.TrackedRoute
	nextRouteID int
	latest      map[string]domain.LatestPrice
	snapshots   map[int][]domain.PriceSnapshot
	models      map[string]domain.ModelVersion
	predictions map[int][]domain.Prediction
	nextPredID  int64
	alerts      map[string]domain.WatchlistAlert
	pingErr     error
	mlPred      domain.Prediction
	mlErr       error
	// ML call bookkeeping + a controllable clock (nil = real time)
	mlCalls         int
	mlLastRequested int
	mlLastEffective int
	clock           func() time.Time
}

func (m *memStore) now() time.Time {
	if m.clock != nil {
		return m.clock()
	}
	return time.Now().UTC()
}

func newMemStore() *memStore {
	airports := map[string]domain.Airport{
		"SVO": {IATACode: "SVO", Name: "Sheremetyevo", CityCode: "MOW", CountryCode: "RU"},
		"LED": {IATACode: "LED", Name: "Pulkovo", CityCode: "LED", CountryCode: "RU"},
		"AER": {IATACode: "AER", Name: "Sochi", CityCode: "AER", CountryCode: "RU"},
		"DME": {IATACode: "DME", Name: "Domodedovo", CityCode: "MOW", CountryCode: "RU"},
		"OVB": {IATACode: "OVB", Name: "Tolmachevo", CityCode: "OVB", CountryCode: "RU"},
		"VKO": {IATACode: "VKO", Name: "Vnukovo", CityCode: "MOW", CountryCode: "RU"},
		"KZN": {IATACode: "KZN", Name: "Kazan", CityCode: "KZN", CountryCode: "RU"},
		"MRV": {IATACode: "MRV", Name: "Mineralnye Vody", CityCode: "MRV", CountryCode: "RU"},
		"VVO": {IATACode: "VVO", Name: "Vladivostok", CityCode: "VVO", CountryCode: "RU"},
	}
	return &memStore{
		usersByID:   make(map[uuid.UUID]domain.User),
		usersByMail: make(map[string]uuid.UUID),
		tokens:      make(map[string]domain.RefreshToken),
		airports:    airports,
		routes:      make(map[int]domain.TrackedRoute),
		latest:      make(map[string]domain.LatestPrice),
		snapshots:   make(map[int][]domain.PriceSnapshot),
		models: map[string]domain.ModelVersion{
			"baseline-v1": {ModelID: 1, Name: "baseline-v1", HorizonDays: 60, IsProduction: true},
		},
		predictions: make(map[int][]domain.Prediction),
		alerts:      make(map[string]domain.WatchlistAlert),
	}
}

func (m *memStore) Ping(context.Context) error { return m.pingErr }

func (m *memStore) Create(_ context.Context, user domain.User) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.usersByMail[user.Email]; exists {
		return domain.User{}, domain.ErrConflict
	}
	now := time.Now().UTC()
	user.CreatedAt, user.UpdatedAt = now, now
	m.usersByID[user.ID] = user
	m.usersByMail[user.Email] = user.ID
	return user, nil
}

func (m *memStore) GetByEmail(_ context.Context, email string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.usersByMail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.usersByID[id], nil
}

func (m *memStore) GetByID(_ context.Context, id uuid.UUID) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersByID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memStore) UpdateProfile(_ context.Context, id uuid.UUID, fullName string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersByID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	u.FullName = fullName
	u.UpdatedAt = time.Now().UTC()
	m.usersByID[id] = u
	return u, nil
}

func (m *memStore) UpdatePassword(_ context.Context, id uuid.UUID, passwordHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersByID[id]
	if !ok {
		return domain.ErrNotFound
	}
	u.PasswordHash = passwordHash
	m.usersByID[id] = u
	return nil
}

type tokenRepoAdapter struct{ *memStore }

func (a tokenRepoAdapter) Create(_ context.Context, t domain.RefreshToken) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tokens[t.TokenHash] = t
	return nil
}
func (a tokenRepoAdapter) GetByHash(_ context.Context, h string) (domain.RefreshToken, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.tokens[h]
	if !ok {
		return domain.RefreshToken{}, domain.ErrNotFound
	}
	return t, nil
}
func (a tokenRepoAdapter) RevokeByHash(_ context.Context, h string, at time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t, ok := a.tokens[h]; ok {
		t.RevokedAt = &at
		a.tokens[h] = t
	}
	return nil
}
func (a tokenRepoAdapter) RevokeAllForUser(_ context.Context, uid uuid.UUID, at time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, t := range a.tokens {
		if t.UserID == uid && t.RevokedAt == nil {
			t.RevokedAt = &at
			a.tokens[k] = t
		}
	}
	return nil
}

type routeRepoAdapter struct{ *memStore }

func (a routeRepoAdapter) ListAirports(_ context.Context) ([]domain.Airport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]domain.Airport, 0, len(a.airports))
	for _, ap := range a.airports {
		out = append(out, ap)
	}
	return out, nil
}

func (a routeRepoAdapter) AirportExists(_ context.Context, iata string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.airports[iata]
	return ok, nil
}

func (a routeRepoAdapter) CreateWithLimit(_ context.Context, origin, destination string, maxActiveRoutes int) (domain.TrackedRoute, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	active := 0
	for _, r := range a.routes {
		if r.IsActive {
			active++
			if r.Origin == origin && r.Destination == destination {
				return domain.TrackedRoute{}, domain.ErrConflict
			}
		}
	}
	if active >= maxActiveRoutes {
		return domain.TrackedRoute{}, domain.ErrFlightLimitReached
	}
	a.nextRouteID++
	rt := domain.TrackedRoute{
		RouteID:     a.nextRouteID,
		Origin:      origin,
		Destination: destination,
		IsActive:    true,
		AddedAt:     time.Now().UTC(),
	}
	a.routes[rt.RouteID] = rt
	return rt, nil
}

func (a routeRepoAdapter) ListActiveOverview(_ context.Context, limit int) ([]domain.TicketOverview, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []domain.TicketOverview
	for _, r := range a.routes {
		if !r.IsActive {
			continue
		}
		item := domain.TicketOverview{Route: r}
		for _, lp := range a.latest {
			if lp.RouteID == r.RouteID {
				cp := lp
				item.LatestPrice = &cp
				break
			}
		}
		if preds := a.predictions[r.RouteID]; len(preds) > 0 {
			p := preds[len(preds)-1]
			item.LatestPrediction = &p
		}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (a routeRepoAdapter) GetByID(_ context.Context, routeID int) (domain.TrackedRoute, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, ok := a.routes[routeID]
	if !ok {
		return domain.TrackedRoute{}, domain.ErrNotFound
	}
	return r, nil
}

func (a routeRepoAdapter) Deactivate(_ context.Context, routeID int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, ok := a.routes[routeID]
	if !ok || !r.IsActive {
		return domain.ErrNotFound
	}
	r.IsActive = false
	a.routes[routeID] = r
	return nil
}

func (a routeRepoAdapter) ListLatestPrices(_ context.Context, routeID int, limit int) ([]domain.LatestPrice, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []domain.LatestPrice
	for _, lp := range a.latest {
		if lp.RouteID == routeID {
			out = append(out, lp)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (a routeRepoAdapter) GetCheapestLatestPrice(_ context.Context, routeID int, departDate time.Time, stops *int16) (domain.LatestPrice, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var best *domain.LatestPrice
	for _, lp := range a.latest {
		if lp.RouteID != routeID || !lp.DepartDate.Equal(domain.DateOnly(departDate)) || (stops != nil && lp.Stops != *stops) {
			continue
		}
		cp := lp
		if best == nil || cp.Price < best.Price {
			best = &cp
		}
	}
	if best == nil {
		return domain.LatestPrice{}, domain.ErrNotFound
	}
	return *best, nil
}

func (a routeRepoAdapter) ListAvailableDates(_ context.Context, routeID int, after time.Time) ([]domain.AvailableDate, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cheapest := map[string]domain.AvailableDate{}
	for _, lp := range a.latest {
		if lp.RouteID != routeID || !lp.DepartDate.After(after) {
			continue
		}
		key := lp.DepartDate.Format("2006-01-02")
		if cur, ok := cheapest[key]; !ok || lp.Price < cur.MinPrice {
			cheapest[key] = domain.AvailableDate{DepartDate: lp.DepartDate, Stops: lp.Stops, MinPrice: lp.Price, Currency: lp.Currency, Airline: lp.Airline, ObservedDate: lp.ObservedDate}
		}
	}
	var out []domain.AvailableDate
	for _, d := range cheapest {
		out = append(out, d)
	}
	return out, nil
}

func (a routeRepoAdapter) ListRouteDaySnapshots(_ context.Context, routeID int, limit int) ([]domain.PriceSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snaps := a.snapshots[routeID]
	if len(snaps) > limit {
		snaps = snaps[:limit]
	}
	return append([]domain.PriceSnapshot(nil), snaps...), nil
}

func (a routeRepoAdapter) ListPriceHistory(_ context.Context, routeID int, _ *time.Time, _ *int16, limit int) ([]domain.PriceSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snaps := a.snapshots[routeID]
	if len(snaps) > limit {
		snaps = snaps[:limit]
	}
	return append([]domain.PriceSnapshot(nil), snaps...), nil
}

func (a routeRepoAdapter) UpsertPriceSnapshot(_ context.Context, s domain.PriceSnapshot) (domain.PriceSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.snapshots[s.RouteID] = append(a.snapshots[s.RouteID], s)
	key := fmt.Sprintf("%d:%s:%d", s.RouteID, s.DepartDate.Format("2006-01-02"), s.Stops)
	a.latest[key] = domain.LatestPrice{
		RouteID:      s.RouteID,
		DepartDate:   s.DepartDate,
		Stops:        s.Stops,
		Price:        s.Price,
		Currency:     s.Currency,
		Airline:      s.Airline,
		DepartureAt:  s.DepartureAt,
		ObservedDate: s.ObservedDate,
		Link:         s.Link,
	}
	return s, nil
}

type predRepoAdapter struct{ *memStore }

func (a predRepoAdapter) EnsureModelVersion(_ context.Context, name string, horizonDays int) (domain.ModelVersion, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if mv, ok := a.models[name]; ok {
		return mv, nil
	}
	mv := domain.ModelVersion{ModelID: len(a.models) + 1, Name: name, HorizonDays: horizonDays}
	a.models[name] = mv
	return mv, nil
}

func (a predRepoAdapter) GetProductionModel(_ context.Context) (domain.ModelVersion, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.models["baseline-v1"], nil
}

func (a predRepoAdapter) Create(_ context.Context, p domain.Prediction) (domain.Prediction, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextPredID++
	p.PredictionID = a.nextPredID
	if p.ModelID == 0 {
		p.ModelID = 1
		if p.ModelName == "" {
			p.ModelName = "baseline-v1"
		}
	}
	p.DropPredicted = p.PDrop >= 0.5
	if p.EffectiveHorizonDays == 0 {
		p.EffectiveHorizonDays = p.HorizonDays
	}
	a.predictions[p.RouteID] = append(a.predictions[p.RouteID], p)
	return p, nil
}

func (a predRepoAdapter) GetLatest(_ context.Context, routeID int, departDate *time.Time, horizonDays *int) (domain.Prediction, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	preds := a.predictions[routeID]
	for i := len(preds) - 1; i >= 0; i-- {
		if departDate != nil && !preds[i].DepartDate.Equal(domain.DateOnly(*departDate)) {
			continue
		}
		if horizonDays == nil || preds[i].HorizonDays == *horizonDays {
			return preds[i], nil
		}
	}
	return domain.Prediction{}, domain.ErrNotFound
}

// latestPredictionFor mirrors the SQL of the alert listing: newest prediction of (route, date, horizon).
func (a *memStore) latestPredictionFor(routeID int, depart time.Time, horizon int) *domain.Prediction {
	preds := a.predictions[routeID]
	for i := len(preds) - 1; i >= 0; i-- {
		if preds[i].DepartDate.Equal(depart) && preds[i].HorizonDays == horizon {
			p := preds[i]
			return &p
		}
	}
	return nil
}

type alertRepoAdapter struct{ *memStore }

func (a alertRepoAdapter) Upsert(_ context.Context, alert domain.WatchlistAlert) (domain.WatchlistAlert, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := fmt.Sprintf("%s:%d:%s:%d", alert.UserID.String(), alert.RouteID, alert.DepartDate.Format("2006-01-02"), alert.HorizonDays)
	now := time.Now().UTC()
	if existing, ok := a.alerts[key]; ok {
		alert.ID = existing.ID
		alert.CreatedAt = existing.CreatedAt
	} else {
		alert.CreatedAt = now
	}
	alert.UpdatedAt = now
	a.alerts[key] = alert
	return alert, nil
}

func (a alertRepoAdapter) ListByUser(_ context.Context, userID uuid.UUID) ([]domain.AlertStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []domain.AlertStatus
	for _, al := range a.alerts {
		if al.UserID != userID {
			continue
		}
		r, ok := a.routes[al.RouteID]
		if !ok || !r.IsActive {
			continue
		}
		st := domain.AlertStatus{Alert: al, Route: r}
		for _, lp := range a.latest {
			if lp.RouteID == r.RouteID && lp.DepartDate.Equal(al.DepartDate) {
				cp := lp
				if st.LatestPrice == nil || cp.Price < st.LatestPrice.Price {
					st.LatestPrice = &cp
				}
			}
		}
		st.LatestPrediction = a.latestPredictionFor(r.RouteID, al.DepartDate, al.HorizonDays)
		out = append(out, st)
	}
	return out, nil
}

func (a alertRepoAdapter) DeleteByUserFlight(_ context.Context, userID uuid.UUID, routeID int, departDate time.Time, horizonDays int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := fmt.Sprintf("%s:%d:%s:%d", userID.String(), routeID, departDate.Format("2006-01-02"), horizonDays)
	if _, ok := a.alerts[key]; !ok {
		return domain.ErrNotFound
	}
	delete(a.alerts, key)
	return nil
}

type mlAdapter struct{ *memStore }

func (a mlAdapter) Predict(_ context.Context, route domain.TrackedRoute, flight domain.LatestPrice, _ []domain.PriceSnapshot, requestedHorizon, effectiveHorizon int) (domain.Prediction, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.mlCalls++
	a.mlLastRequested, a.mlLastEffective = requestedHorizon, effectiveHorizon
	if a.mlErr != nil {
		return domain.Prediction{}, a.mlErr
	}
	p := a.mlPred
	p.RouteID = route.RouteID
	p.PredictedAt = a.now()
	p.ObservedDate = domain.DateOnly(a.now())
	p.HorizonDays = requestedHorizon
	p.EffectiveHorizonDays = effectiveHorizon
	p.DepartDate = flight.DepartDate
	p.Stops = flight.Stops
	p.PriceNow = flight.Price
	return p, nil
}

func setupTestRouter(t *testing.T, authRPS float64, authBurst int) (http.Handler, *memStore) {
	t.Helper()
	store := newMemStore()
	store.mlPred = domain.Prediction{
		PDrop:         0.84,
		DropPredicted: true,
		HorizonDays:   60,
		ModelName:     "v1-test",
	}

	cfg := config.Config{
		AppEnv:             "test",
		MaxBodyBytes:       1 << 20,
		AllowedOrigins:     []string{"http://localhost:3000"},
		JWTSecret:          "0123456789abcdef0123456789abcdef",
		JWTIssuer:          "test-issuer",
		JWTAudience:        "test-audience",
		AccessTokenTTL:     15 * time.Minute,
		RefreshTokenTTL:    24 * time.Hour,
		InternalAPIKey:     "internal-secret-key-24chars",
		MaxAnalyzedFlights: 5,
		AuthRateLimitRPS:   authRPS,
		AuthRateLimitBurst: authBurst,
		APIRateLimitRPS:    100,
		APIRateLimitBurst:  100,
	}

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	jwtMgr := security.NewTokenManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)

	authSvc := service.NewAuthService(store, tokenRepoAdapter{store}, jwtMgr)
	accountSvc := service.NewAccountService(store, tokenRepoAdapter{store})
	ticketSvc := service.NewTicketService(routeRepoAdapter{store}, predRepoAdapter{store}, mlAdapter{store}, cfg.MaxAnalyzedFlights, service.WithClock(store.now))
	alertSvc := service.NewAlertService(alertRepoAdapter{store}, routeRepoAdapter{store}, ticketSvc, service.WithAlertClock(store.now))

	router, err := transport.NewRouter(transport.RouterDeps{
		Config:     cfg,
		Logger:     logger,
		JWTManager: jwtMgr,
		Health:     handlers.NewHealthHandler(store),
		Auth:       handlers.NewAuthHandler(authSvc),
		Account:    handlers.NewAccountHandler(accountSvc),
		Tickets:    handlers.NewTicketsHandler(ticketSvc),
		Alerts:     handlers.NewAlertsHandler(alertSvc),
		InternalML: handlers.NewInternalMLHandler(ticketSvc),
	})
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	return router, store
}

func doReq(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestFullMVPFlowAndMVPLimit(t *testing.T) {
	departDate := time.Now().UTC().AddDate(0, 0, 45).Format("2006-01-02") // 45 days ahead, always in the future
	router, store := setupTestRouter(t, 50, 50)

	// 1. Health & Readiness + Security Headers
	res := doReq(t, router, http.MethodGet, "/healthz", nil, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", res.Code)
	}
	if res.Header().Get("X-Content-Type-Options") != "nosniff" || res.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing security headers")
	}

	store.pingErr = errors.New("db down")
	res = doReq(t, router, http.MethodGet, "/readyz", nil, nil)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on /readyz when db down, got %d", res.Code)
	}
	store.pingErr = nil
	res = doReq(t, router, http.MethodGet, "/readyz", nil, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on /readyz, got %d", res.Code)
	}

	// 2. Register & Login & Refresh Rotation
	res = doReq(t, router, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email":     "Kirill@Example.com",
		"password":  "SecretPass1",
		"full_name": "Kirill",
	}, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", res.Code, res.Body.String())
	}

	var authResp service.AuthTokens
	if err := json.Unmarshal(res.Body.Bytes(), &authResp); err != nil {
		t.Fatalf("decode auth resp: %v", err)
	}
	authHeader := map[string]string{"Authorization": "Bearer " + authResp.AccessToken}

	// Strict JSON rejects unknown fields
	res = doReq(t, router, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email":    "kirill@example.com",
		"password": "SecretPass1",
		"admin":    true,
	}, nil)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unknown JSON field, got %d", res.Code)
	}

	// Refresh rotation & reuse protection
	res = doReq(t, router, http.MethodPost, "/api/v1/auth/refresh", map[string]any{
		"refresh_token": authResp.RefreshToken,
	}, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on refresh, got %d", res.Code)
	}

	// Reusing old refresh token must fail (401)
	res = doReq(t, router, http.MethodPost, "/api/v1/auth/refresh", map[string]any{
		"refresh_token": authResp.RefreshToken,
	}, nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on refresh token reuse, got %d", res.Code)
	}

	// Re-login after token reuse revocation
	res = doReq(t, router, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email":    "kirill@example.com",
		"password": "SecretPass1",
	}, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d", res.Code)
	}
	_ = json.Unmarshal(res.Body.Bytes(), &authResp)
	authHeader["Authorization"] = "Bearer " + authResp.AccessToken

	// 3. Account GET + PATCH
	res = doReq(t, router, http.MethodPatch, "/api/v1/account", map[string]any{
		"full_name": "Kirill Luzin",
	}, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Kirill Luzin") {
		t.Fatalf("expected updated profile, got %d: %s", res.Code, res.Body.String())
	}

	// 4. Airports list + Create 5 tracked routes (MVP limit), 6th must fail with 409 Conflict
	res = doReq(t, router, http.MethodGet, "/api/v1/airports", nil, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "SVO") {
		t.Fatalf("expected 200 with airports list, got %d", res.Code)
	}

	routes := [][2]string{
		{"SVO", "LED"},
		{"SVO", "AER"},
		{"DME", "OVB"},
		{"VKO", "KZN"},
		{"VKO", "MRV"},
	}
	var firstRouteID int
	for i, rt := range routes {
		res = doReq(t, router, http.MethodPost, "/api/v1/tickets", map[string]any{
			"origin":      rt[0],
			"destination": rt[1],
		}, authHeader)
		if res.Code != http.StatusCreated {
			t.Fatalf("expected 201 for route %d, got %d: %s", i+1, res.Code, res.Body.String())
		}
		if i == 0 {
			var payload struct {
				Route domain.TrackedRoute `json:"route"`
			}
			_ = json.Unmarshal(res.Body.Bytes(), &payload)
			firstRouteID = payload.Route.RouteID
		}
	}

	// 6th route must be blocked by MVP limit
	res = doReq(t, router, http.MethodPost, "/api/v1/tickets", map[string]any{
		"origin":      "SVO",
		"destination": "VVO",
	}, authHeader)
	if res.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on 6th route, got %d: %s", res.Code, res.Body.String())
	}

	firstRouteIDStr := fmt.Sprintf("%d", firstRouteID)

	// 5. End users cannot inject price snapshots directly; only internal scraper endpoint accepts them
	res = doReq(t, router, http.MethodPost, "/api/v1/tickets/"+firstRouteIDStr+"/snapshots", map[string]any{
		"depart_date": departDate,
		"stops":       0,
		"price":       1.0,
		"currency":    "RUB",
	}, authHeader)
	if res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on public snapshot endpoint, got %d", res.Code)
	}

	// Internal active routes listing for collector auto-discovery
	res = doReq(t, router, http.MethodGet, "/api/v1/internal/routes", nil, map[string]string{"X-Internal-API-Key": "wrong-key"})
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong internal api key for /internal/routes, got %d", res.Code)
	}
	res = doReq(t, router, http.MethodGet, "/api/v1/internal/routes", nil, map[string]string{"X-Internal-API-Key": "internal-secret-key-24chars"})
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"count":5`) {
		t.Fatalf("expected 200 with 5 active routes, got %d: %s", res.Code, res.Body.String())
	}

	// Internal scraper snapshot + ML prediction ingestion
	res = doReq(t, router, http.MethodPost, "/api/v1/internal/snapshots", map[string]any{
		"route_id":      firstRouteID,
		"depart_date":   departDate,
		"stops":         0,
		"price":         9500.50,
		"currency":      "RUB",
		"airline":       "Aeroflot",
		"flight_number": "SU101",
	}, map[string]string{"X-Internal-API-Key": "internal-secret-key-24chars"})
	if res.Code != http.StatusCreated {
		t.Fatalf("expected 201 on internal snapshot, got %d: %s", res.Code, res.Body.String())
	}

	res = doReq(t, router, http.MethodPost, "/api/v1/internal/predictions", map[string]any{
		"route_id":     firstRouteID,
		"depart_date":  departDate,
		"stops":        0,
		"price_now":    9500.50,
		"horizon_days": 60,
		"p_drop":       0.91,
		"model_name":   "py-ml-v1",
	}, map[string]string{"X-Internal-API-Key": "wrong-key"})
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong internal api key, got %d", res.Code)
	}

	res = doReq(t, router, http.MethodPost, "/api/v1/internal/predictions", map[string]any{
		"route_id":     firstRouteID,
		"depart_date":  departDate,
		"stops":        0,
		"price_now":    9500.50,
		"horizon_days": 60,
		"p_drop":       0.91,
		"model_name":   "py-ml-v1",
	}, map[string]string{"X-Internal-API-Key": "internal-secret-key-24chars"})
	if res.Code != http.StatusCreated {
		t.Fatalf("expected 201 on valid internal ml prediction, got %d: %s", res.Code, res.Body.String())
	}

	// 6. Alerts (Watchlist) triggered evaluation
	res = doReq(t, router, http.MethodPut, "/api/v1/alerts/"+firstRouteIDStr, map[string]any{
		"min_probability": 0.75,
		"is_enabled":      true,
	}, authHeader)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400: an alert must name a flight date and a horizon, got %d: %s", res.Code, res.Body.String())
	}
	res = doReq(t, router, http.MethodPut, "/api/v1/alerts/"+firstRouteIDStr, map[string]any{
		"depart_date":     departDate,
		"horizon_days":    90,
		"min_probability": 0.75,
	}, authHeader)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for a horizon without a model (90), got %d: %s", res.Code, res.Body.String())
	}
	res = doReq(t, router, http.MethodPut, "/api/v1/alerts/"+firstRouteIDStr, map[string]any{
		"depart_date":     departDate,
		"horizon_days":    60,
		"min_probability": 0.75,
		"is_enabled":      true,
	}, authHeader)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on upsert alert, got %d: %s", res.Code, res.Body.String())
	}

	res = doReq(t, router, http.MethodGet, "/api/v1/alerts", nil, authHeader)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on list alerts, got %d", res.Code)
	}
	var alertsResp struct {
		Alerts []domain.AlertStatus `json:"alerts"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &alertsResp)
	if len(alertsResp.Alerts) != 1 || !alertsResp.Alerts[0].Triggered {
		t.Fatalf("expected 1 triggered alert, got %+v", alertsResp.Alerts)
	}
	// 45 days to departure, 60 requested -> the window is cut at the departure date
	if a := alertsResp.Alerts[0]; a.DaysToDeparture != 45 || a.EffectiveHorizonDays != 45 || a.Alert.HorizonDays != 60 {
		t.Fatalf("expected days=45 effective=45 horizon=60, got days=%d effective=%d horizon=%d", a.DaysToDeparture, a.EffectiveHorizonDays, a.Alert.HorizonDays)
	}

	// 7. Refresh prediction for ONE flight (route + departure date + horizon) via the ML client
	refreshURL := "/api/v1/tickets/" + firstRouteIDStr + "/prediction/refresh"
	res = doReq(t, router, http.MethodPost, refreshURL, nil, authHeader)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without depart_date, got %d: %s", res.Code, res.Body.String())
	}
	// early stopping: 60 requested, flight leaves in 45 days -> effective window is 45
	res = doReq(t, router, http.MethodPost, refreshURL, map[string]any{"depart_date": departDate, "horizon_days": 60}, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"horizon_days":60`) || !strings.Contains(res.Body.String(), `"effective_horizon_days":45`) {
		t.Fatalf("expected 200 with horizon 60 / effective 45, got %d: %s", res.Code, res.Body.String())
	}
	// default horizon when omitted (60)
	res = doReq(t, router, http.MethodPost, refreshURL, map[string]any{"depart_date": departDate}, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"horizon_days":60`) {
		t.Fatalf("expected default horizon 60, got %d: %s", res.Code, res.Body.String())
	}
	res = doReq(t, router, http.MethodPost, refreshURL, map[string]any{"depart_date": departDate, "horizon_days": 7}, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"horizon_days":7`) || !strings.Contains(res.Body.String(), `"effective_horizon_days":7`) {
		t.Fatalf("expected 200 with horizon 7 / effective 7, got %d: %s", res.Code, res.Body.String())
	}
	// only horizons that have a model are accepted
	for _, bad := range []int{400, 90, 5, -1} {
		res = doReq(t, router, http.MethodPost, refreshURL, map[string]any{"depart_date": departDate, "horizon_days": bad}, authHeader)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for horizon_days=%d, got %d", bad, res.Code)
		}
	}
	// departed / same-day / unparsable dates and dates without prices
	for _, bad := range []string{
		time.Now().UTC().AddDate(0, 0, -3).Format("2006-01-02"),
		time.Now().UTC().Format("2006-01-02"),
		"nope",
		time.Now().UTC().AddDate(0, 0, 10).Format("2006-01-02"), // no offer collected for that date
	} {
		res = doReq(t, router, http.MethodPost, refreshURL, map[string]any{"depart_date": bad, "horizon_days": 7}, authHeader)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for depart_date=%q, got %d: %s", bad, res.Code, res.Body.String())
		}
	}

	// details for a flight: selected flight + prediction of exactly that date and horizon
	res = doReq(t, router, http.MethodGet, "/api/v1/tickets/"+firstRouteIDStr+"?depart_date="+departDate+"&horizon_days=60", nil, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"selected_flight"`) ||
		!strings.Contains(res.Body.String(), `"effective_horizon_days":45`) || !strings.Contains(res.Body.String(), `"days_to_departure":45`) {
		t.Fatalf("expected flight details (selected_flight, days=45, effective=45), got %d: %s", res.Code, res.Body.String())
	}
	res = doReq(t, router, http.MethodGet, "/api/v1/tickets/"+firstRouteIDStr+"?depart_date="+departDate+"&horizon_days=7", nil, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"horizon_days":7`) {
		t.Fatalf("expected ticket details with 7d prediction, got %d: %s", res.Code, res.Body.String())
	}
	// a prediction of another departure date must not leak into this flight's details
	res = doReq(t, router, http.MethodGet, "/api/v1/tickets/"+firstRouteIDStr+"?depart_date="+time.Now().UTC().AddDate(0, 0, 20).Format("2006-01-02")+"&horizon_days=7", nil, authHeader)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"latest_prediction"`) {
		t.Fatalf("expected no prediction for another date, got %d: %s", res.Code, res.Body.String())
	}
	res = doReq(t, router, http.MethodGet, "/api/v1/tickets/"+firstRouteIDStr+"?horizon_days=90", nil, authHeader)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for horizon_days=90 in details, got %d", res.Code)
	}

	// available dates feed the date picker
	res = doReq(t, router, http.MethodGet, "/api/v1/tickets/"+firstRouteIDStr+"/available-dates", nil, authHeader)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), departDate) || !strings.Contains(res.Body.String(), `"allowed_horizons":[7,14,30,60]`) {
		t.Fatalf("expected available dates incl. %s, got %d: %s", departDate, res.Code, res.Body.String())
	}

	// 8. delete the alert: it is identified by route + date + horizon
	res = doReq(t, router, http.MethodDelete, "/api/v1/alerts/"+firstRouteIDStr+"?depart_date="+departDate+"&horizon_days=14", nil, authHeader)
	if res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for another horizon of the same flight, got %d", res.Code)
	}
	res = doReq(t, router, http.MethodDelete, "/api/v1/alerts/"+firstRouteIDStr+"?depart_date="+departDate+"&horizon_days=60", nil, authHeader)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 on alert delete, got %d: %s", res.Code, res.Body.String())
	}
}

// TestAlertWindowShrinksAsDepartureApproaches covers the alert lifecycle of one flight: the effective window
// is min(horizon, days to departure), so the alert moves to a shorter-horizon model as the flight gets closer,
// predictions are re-scored on a new day, and the alert expires once the flight has left.
func TestAlertWindowShrinksAsDepartureApproaches(t *testing.T) {
	depart := domain.DateOnly(time.Now().UTC().AddDate(0, 0, 40))
	now := depart.AddDate(0, 0, -11).Add(10 * time.Hour) // 11 days before departure
	store := newMemStore()
	store.clock = func() time.Time { return now }
	store.mlPred = domain.Prediction{PDrop: 0.2, ModelName: "gb-test"}

	store.routes[1] = domain.TrackedRoute{RouteID: 1, Origin: "LED", Destination: "SVO", IsActive: true}
	store.latest["1:flight"] = domain.LatestPrice{RouteID: 1, DepartDate: depart, Price: 5000, Currency: "RUB"}

	ticketSvc := service.NewTicketService(routeRepoAdapter{store}, predRepoAdapter{store}, mlAdapter{store}, 5, service.WithClock(store.now))
	alertSvc := service.NewAlertService(alertRepoAdapter{store}, routeRepoAdapter{store}, ticketSvc, service.WithAlertClock(store.now))
	ctx := context.Background()
	user := uuid.New()
	if _, err := alertSvc.UpsertAlert(ctx, service.UpsertAlertInput{
		UserID: user, RouteID: 1, DepartDate: depart.Format("2006-01-02"), HorizonDays: 14, MinProbability: 0.7, IsEnabled: true,
	}); err != nil {
		t.Fatalf("upsert alert: %v", err)
	}

	list := func() domain.AlertStatus {
		items, err := alertSvc.ListAlerts(ctx, user)
		if err != nil || len(items) != 1 {
			t.Fatalf("list alerts: %v %+v", err, items)
		}
		return items[0]
	}

	// day -11: 14 requested, 11 left -> window 11 (nearest model is the 14d one)
	st := list()
	if st.DaysToDeparture != 11 || st.EffectiveHorizonDays != 11 || st.Alert.HorizonDays != 14 || st.Expired {
		t.Fatalf("day -11: unexpected status %+v", st)
	}
	if store.mlCalls != 1 || store.mlLastRequested != 14 || store.mlLastEffective != 11 {
		t.Fatalf("day -11: expected 1 ML call (14 -> 11), got calls=%d requested=%d effective=%d", store.mlCalls, store.mlLastRequested, store.mlLastEffective)
	}
	if st.LatestPrediction == nil || st.LatestPrediction.EffectiveHorizonDays != 11 {
		t.Fatalf("day -11: prediction must carry the effective window, got %+v", st.LatestPrediction)
	}

	// same day again: the prediction is fresh, no new ML call
	list()
	if store.mlCalls != 1 {
		t.Fatalf("expected the fresh prediction to be reused, got %d ML calls", store.mlCalls)
	}

	// next day (10 days left): re-scored with window 10 (the ML service now answers with the 7d model)
	now = now.AddDate(0, 0, 1)
	st = list()
	if st.DaysToDeparture != 10 || st.EffectiveHorizonDays != 10 || store.mlCalls != 2 || store.mlLastEffective != 10 {
		t.Fatalf("day -10: expected re-score with window 10, got status=%+v calls=%d effective=%d", st, store.mlCalls, store.mlLastEffective)
	}

	// a failing ML service must not break the listing; the old prediction stays visible
	store.mlErr = errors.New("ml down")
	now = now.AddDate(0, 0, 1)
	st = list()
	if st.LatestPrediction == nil || st.EffectiveHorizonDays != 9 {
		t.Fatalf("day -9 with ML down: expected the stale prediction and window 9, got %+v", st)
	}
	store.mlErr = nil

	// departure day: expired, never triggered, never re-scored
	calls := store.mlCalls
	store.mlPred.PDrop = 0.99
	now = depart.Add(8 * time.Hour)
	st = list()
	if !st.Expired || st.Triggered || store.mlCalls != calls {
		t.Fatalf("departure day: expected expired alert without ML call, got %+v (calls %d -> %d)", st, calls, store.mlCalls)
	}
}

func TestAuthRateLimiter(t *testing.T) {
	router, _ := setupTestRouter(t, 1, 2)
	for i := 0; i < 2; i++ {
		res := doReq(t, router, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"email": "a@b.com", "password": "Password1",
		}, nil)
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 before rate limit, got %d", res.Code)
		}
	}
	res := doReq(t, router, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email": "a@b.com", "password": "Password1",
	}, nil)
	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 TooManyRequests, got %d", res.Code)
	}
}
