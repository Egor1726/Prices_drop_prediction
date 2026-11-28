package handlers

import (
	"net/http"

	"github.com/KiRy6A/Prices_drop_prediction/internal/service"
	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	auth *service.AuthService
}

func NewAuthHandler(auth *service.AuthService) *AuthHandler {
	return &AuthHandler{auth: auth}
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if !bindStrictJSON(c, &req) {
		return
	}

	tokens, err := h.auth.Register(
		c.Request.Context(),
		req.Email, req.Password, req.FullName,
		c.Request.UserAgent(), c.ClientIP(),
	)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tokens)
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if !bindStrictJSON(c, &req) {
		return
	}

	tokens, err := h.auth.Login(
		c.Request.Context(),
		req.Email, req.Password,
		c.Request.UserAgent(), c.ClientIP(),
	)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, tokens)
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	var req refreshRequest
	if !bindStrictJSON(c, &req) {
		return
	}

	tokens, err := h.auth.Refresh(
		c.Request.Context(),
		req.RefreshToken,
		c.Request.UserAgent(), c.ClientIP(),
	)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, tokens)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	var req refreshRequest
	if !bindStrictJSON(c, &req) {
		return
	}
	if err := h.auth.Logout(c.Request.Context(), req.RefreshToken); err != nil {
		respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "logged_out"})
}
