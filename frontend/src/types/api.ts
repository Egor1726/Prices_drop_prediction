export type UserRole = 'user' | 'admin';

export interface User {
  id: string;
  email: string;
  full_name: string;
  role: UserRole;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface AuthTokens {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
  user: User;
}

export interface Airport {
  iata_code: string;
  name: string;
  city_code: string;
  country_code: string;
  time_zone: string;
  lat: number;
  lon: number;
}

export interface TrackedRoute {
  route_id: number;
  origin: string;
  destination: string;
  is_active: boolean;
  added_at: string;
}

export interface LatestPrice {
  route_id: number;
  depart_date: string;
  stops: number;
  price: number;
  currency: string;
  airline: string;
  departure_at?: string;
  observed_date: string;
  link?: string;
}

export interface PriceSnapshot {
  observed_date: string;
  observed_at: string;
  run_id?: number;
  route_id: number;
  depart_date: string;
  return_date?: string;
  stops: number;
  price: number;
  currency: string;
  market: string;
  airline: string;
  flight_number: string;
  departure_at?: string;
  duration_min?: number;
  found_at?: string;
  link?: string;
  source: string;
}

export interface Prediction {
  prediction_id: number;
  predicted_at: string;
  model_id: number;
  model_name?: string;
  observed_date: string;
  route_id: number;
  depart_date: string;
  stops: number;
  price_now: number;
  /** Horizon the user asked for (7/14/30/60). */
  horizon_days: number;
  /** Real window: min(horizon_days, days to departure at prediction time). */
  effective_horizon_days: number;
  p_drop: number;
  drop_predicted: boolean;
}

/** Cheapest current offer for one future departure date (feeds the calendar). */
export interface AvailableDate {
  depart_date: string;
  stops: number;
  min_price: number;
  currency: string;
  airline: string;
  observed_date: string;
}

export interface AvailableDatesResponse {
  route_id: number;
  dates: AvailableDate[];
  allowed_horizons: number[];
}

export interface TicketOverview {
  route: TrackedRoute;
  latest_price?: LatestPrice;
  latest_prediction?: Prediction;
}

export interface TicketsListResponse {
  tickets: TicketOverview[];
  count: number;
  max_analyzed_flights: number;
}

export interface TicketDetails {
  route: TrackedRoute;
  latest_prices: LatestPrice[];
  latest_prediction?: Prediction;
  price_history: PriceSnapshot[];
  /** Present when a departure date was requested. */
  selected_flight?: LatestPrice;
  days_to_departure?: number;
  effective_horizon_days?: number;
}

export interface WatchlistAlert {
  id: string;
  user_id: string;
  route_id: number;
  depart_date: string;
  horizon_days: number;
  target_price?: number;
  min_probability: number;
  is_enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface AlertStatus {
  alert: WatchlistAlert;
  route: TrackedRoute;
  latest_price?: LatestPrice;
  latest_prediction?: Prediction;
  days_to_departure: number;
  /** min(horizon_days, days_to_departure), recomputed on every read. */
  effective_horizon_days: number;
  /** The flight already left: the alert is inactive. */
  expired: boolean;
  triggered: boolean;
  trigger_reason?: string;
}
