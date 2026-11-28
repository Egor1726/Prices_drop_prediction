package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/KiRy6A/Prices_drop_prediction/internal/security"
	"github.com/google/uuid"
)

type AccountService struct {
	users  domain.UserRepository
	tokens domain.RefreshTokenRepository
}

func NewAccountService(users domain.UserRepository, tokens domain.RefreshTokenRepository) *AccountService {
	return &AccountService{users: users, tokens: tokens}
}

func (s *AccountService) GetProfile(ctx context.Context, userID uuid.UUID) (domain.User, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if !user.IsActive {
		return domain.User{}, domain.ErrForbidden
	}
	return user, nil
}

func (s *AccountService) UpdateProfile(ctx context.Context, userID uuid.UUID, fullName string) (domain.User, error) {
	fullName = strings.TrimSpace(fullName)
	if len(fullName) < 2 || len(fullName) > 100 {
		return domain.User{}, fmt.Errorf("%w: full_name must be between 2 and 100 characters", domain.ErrValidation)
	}
	return s.users.UpdateProfile(ctx, userID, fullName)
}

func (s *AccountService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	if err := validatePasswordStrength(newPassword); err != nil {
		return fmt.Errorf("%w: %s", domain.ErrValidation, err.Error())
	}

	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if !user.IsActive {
		return domain.ErrForbidden
	}

	ok, err := security.VerifyPassword(currentPassword, user.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthorized
	}

	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	if err := s.users.UpdatePassword(ctx, userID, hash); err != nil {
		return err
	}
	return s.tokens.RevokeAllForUser(ctx, userID, time.Now().UTC())
}
