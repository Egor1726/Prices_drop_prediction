package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/KiRy6A/Prices_drop_prediction/internal/security"
	"github.com/google/uuid"
)

type AuthTokens struct {
	AccessToken      string      `json:"access_token"`
	RefreshToken     string      `json:"refresh_token"`
	TokenType        string      `json:"token_type"`
	ExpiresInSeconds int64       `json:"expires_in"`
	User             domain.User `json:"user"`
}

type AuthService struct {
	users  domain.UserRepository
	tokens domain.RefreshTokenRepository
	jwt    *security.TokenManager
}

func NewAuthService(users domain.UserRepository, tokens domain.RefreshTokenRepository, jwt *security.TokenManager) *AuthService {
	return &AuthService{
		users:  users,
		tokens: tokens,
		jwt:    jwt,
	}
}

func (s *AuthService) Register(ctx context.Context, email, password, fullName, userAgent, ip string) (AuthTokens, error) {
	normEmail, err := normalizeEmail(email)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("%w: invalid email address", domain.ErrValidation)
	}
	fullName = strings.TrimSpace(fullName)
	if len(fullName) < 2 || len(fullName) > 100 {
		return AuthTokens{}, fmt.Errorf("%w: full_name must be between 2 and 100 characters", domain.ErrValidation)
	}
	if err := validatePasswordStrength(password); err != nil {
		return AuthTokens{}, fmt.Errorf("%w: %s", domain.ErrValidation, err.Error())
	}

	hash, err := security.HashPassword(password)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("hash password: %w", err)
	}

	user, err := s.users.Create(ctx, domain.User{
		ID:           uuid.New(),
		Email:        normEmail,
		PasswordHash: hash,
		FullName:     fullName,
		Role:         domain.RoleUser,
		IsActive:     true,
	})
	if err != nil {
		return AuthTokens{}, err
	}

	return s.issueTokenPair(ctx, user, userAgent, ip)
}

func (s *AuthService) Login(ctx context.Context, email, password, userAgent, ip string) (AuthTokens, error) {
	normEmail, err := normalizeEmail(email)
	if err != nil {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	if password == "" || len(password) > 128 {
		return AuthTokens{}, domain.ErrUnauthorized
	}

	user, err := s.users.GetByEmail(ctx, normEmail)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		return AuthTokens{}, err
	}
	if !user.IsActive {
		return AuthTokens{}, domain.ErrForbidden
	}

	ok, err := security.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return AuthTokens{}, domain.ErrUnauthorized
	}

	return s.issueTokenPair(ctx, user, userAgent, ip)
}

func (s *AuthService) Refresh(ctx context.Context, rawRefreshToken, userAgent, ip string) (AuthTokens, error) {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	tokenHash := security.HashToken(rawRefreshToken)

	stored, err := s.tokens.GetByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		return AuthTokens{}, err
	}

	now := time.Now().UTC()
	if stored.RevokedAt != nil {
		// Revoke all sessions on suspected refresh token reuse.
		_ = s.tokens.RevokeAllForUser(ctx, stored.UserID, now)
		return AuthTokens{}, domain.ErrUnauthorized
	}
	if now.After(stored.ExpiresAt) {
		return AuthTokens{}, domain.ErrUnauthorized
	}

	if err := s.tokens.RevokeByHash(ctx, tokenHash, now); err != nil {
		return AuthTokens{}, err
	}

	user, err := s.users.GetByID(ctx, stored.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		return AuthTokens{}, err
	}
	if !user.IsActive {
		return AuthTokens{}, domain.ErrForbidden
	}

	return s.issueTokenPair(ctx, user, userAgent, ip)
}

func (s *AuthService) Logout(ctx context.Context, rawRefreshToken string) error {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return nil
	}
	return s.tokens.RevokeByHash(ctx, security.HashToken(rawRefreshToken), time.Now().UTC())
}

func (s *AuthService) issueTokenPair(ctx context.Context, user domain.User, userAgent, ip string) (AuthTokens, error) {
	accessToken, err := s.jwt.IssueAccessToken(user)
	if err != nil {
		return AuthTokens{}, err
	}
	rawRefresh, refreshHash, err := security.GenerateRefreshToken()
	if err != nil {
		return AuthTokens{}, err
	}

	now := time.Now().UTC()
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	err = s.tokens.Create(ctx, domain.RefreshToken{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: refreshHash,
		ExpiresAt: now.Add(s.jwt.RefreshTTL()),
		UserAgent: userAgent,
		IPAddress: ip,
		CreatedAt: now,
	})
	if err != nil {
		return AuthTokens{}, err
	}

	return AuthTokens{
		AccessToken:      accessToken,
		RefreshToken:     rawRefresh,
		TokenType:        "Bearer",
		ExpiresInSeconds: int64(s.jwt.AccessTTL().Seconds()),
		User:             user,
	}, nil
}

func normalizeEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || len(trimmed) > 254 {
		return "", errors.New("invalid email length")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed {
		return "", errors.New("invalid email format")
	}
	return trimmed, nil
}

func validatePasswordStrength(password string) error {
	if len(password) < 8 || len(password) > 128 {
		return errors.New("password must be between 8 and 128 characters")
	}
	var hasLetter, hasDigit bool
	for _, ch := range password {
		switch {
		case (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z'):
			hasLetter = true
		case ch >= '0' && ch <= '9':
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return errors.New("password must contain at least one letter and one digit")
	}
	return nil
}
