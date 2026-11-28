package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UserRepo struct {
	pool *pgxpool.Pool
}

func NewUserRepo(pool *pgxpool.Pool) *UserRepo {
	return &UserRepo{pool: pool}
}

func (r *UserRepo) Create(ctx context.Context, user domain.User) (domain.User, error) {
	if user.ID == uuid.Nil {
		user.ID = uuid.New()
	}
	if user.Role == "" {
		user.Role = domain.RoleUser
	}

	const query = `
		INSERT INTO users (id, email, password_hash, full_name, role, is_active)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, email, password_hash, full_name, role, is_active, created_at, updated_at`

	var out domain.User
	err := r.pool.QueryRow(ctx, query,
		user.ID, user.Email, user.PasswordHash, user.FullName, string(user.Role), user.IsActive,
	).Scan(
		&out.ID, &out.Email, &out.PasswordHash, &out.FullName, &out.Role, &out.IsActive, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.User{}, domain.ErrConflict
		}
		return domain.User{}, fmt.Errorf("insert user: %w", err)
	}
	return out, nil
}

func (r *UserRepo) GetByEmail(ctx context.Context, email string) (domain.User, error) {
	const query = `
		SELECT id, email, password_hash, full_name, role, is_active, created_at, updated_at
		FROM users
		WHERE email = $1`

	var out domain.User
	err := r.pool.QueryRow(ctx, query, email).Scan(
		&out.ID, &out.Email, &out.PasswordHash, &out.FullName, &out.Role, &out.IsActive, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, fmt.Errorf("get user by email: %w", err)
	}
	return out, nil
}

func (r *UserRepo) GetByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	const query = `
		SELECT id, email, password_hash, full_name, role, is_active, created_at, updated_at
		FROM users
		WHERE id = $1`

	var out domain.User
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&out.ID, &out.Email, &out.PasswordHash, &out.FullName, &out.Role, &out.IsActive, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, fmt.Errorf("get user by id: %w", err)
	}
	return out, nil
}

func (r *UserRepo) UpdateProfile(ctx context.Context, id uuid.UUID, fullName string) (domain.User, error) {
	const query = `
		UPDATE users
		SET full_name = $2, updated_at = $3
		WHERE id = $1 AND is_active = TRUE
		RETURNING id, email, password_hash, full_name, role, is_active, created_at, updated_at`

	var out domain.User
	err := r.pool.QueryRow(ctx, query, id, fullName, time.Now().UTC()).Scan(
		&out.ID, &out.Email, &out.PasswordHash, &out.FullName, &out.Role, &out.IsActive, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, fmt.Errorf("update user profile: %w", err)
	}
	return out, nil
}

func (r *UserRepo) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	const query = `
		UPDATE users
		SET password_hash = $2, updated_at = $3
		WHERE id = $1 AND is_active = TRUE`

	tag, err := r.pool.Exec(ctx, query, id, passwordHash, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
