package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/httprate"
	"github.com/monero-merchant/monero-merchant/backend/internal/core/models"
	"github.com/monero-merchant/monero-merchant/backend/internal/core/utils"
)

type AuthHandler struct {
	service *AuthService
	limiter *httprate.RateLimiter
}

func NewAuthHandler(service *AuthService) *AuthHandler {
	return &AuthHandler{
		service: service,
		limiter: httprate.NewRateLimiter(10, 15*time.Minute),
	}
}

type loginVendorRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type loginPosRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	VendorID uint   `json:"vendor_id"`
}

type loginResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	VendorID     uint   `json:"vendor_id,omitempty"`
}

func (h *AuthHandler) LoginAdmin(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)

	var req loginVendorRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Rate limit based on admin name
	key := fmt.Sprintf("admin:%s", req.Name)
	if h.limiter.RespondOnLimit(w, r, key) {
		return
	}

	accessToken, refreshToken, err := h.service.AuthenticateAdmin(ctx, req.Name, req.Password)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}

	resp := loginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
	io.Copy(io.Discard, r.Body)
}

func (h *AuthHandler) LoginVendor(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)

	var req loginVendorRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Rate limit based on vendor name
	key := fmt.Sprintf("vendor:%s", req.Name)
	if h.limiter.RespondOnLimit(w, r, key) {
		return
	}

	accessToken, refreshToken, vendorID, err := h.service.AuthenticateVendor(ctx, req.Name, req.Password)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}

	resp := loginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		VendorID:     vendorID,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
	io.Copy(io.Discard, r.Body)
}

func (h *AuthHandler) LoginPos(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)

	var req loginPosRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Rate limit based on vendor ID and POS name
	key := fmt.Sprintf("pos:%d:%s", req.VendorID, req.Name)
	if h.limiter.RespondOnLimit(w, r, key) {
		return
	}

	accessToken, refreshToken, err := h.service.AuthenticatePos(ctx, req.VendorID, req.Name, req.Password)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}

	resp := loginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
	io.Copy(io.Discard, r.Body)
}

type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type RefreshTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func (h *AuthHandler) RefreshToken(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)

	var req RefreshTokenRequest

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	accessToken, refreshToken, err := h.service.RefreshToken(ctx, req.RefreshToken)
	if errors.Is(err, ErrInvalidRefreshToken) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err != nil {
		log.Printf("Token refresh failed: %v", err)
		http.Error(w, "Failed to refresh token", http.StatusInternalServerError)
		return
	}

	resp := RefreshTokenResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
	io.Copy(io.Discard, r.Body)
}

type UpdatePasswordRequest struct {
	CurrentPassword string `json:"current_password,omitempty"` // Optional: always except for vendor updating pos password
	NewPassword     string `json:"new_password"`
	PosID           *uint  `json:"pos_id,omitempty"` // Optional: only for vendor updating POS password
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var req RefreshTokenRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	err := h.service.Logout(ctx, req.RefreshToken)
	if errors.Is(err, ErrInvalidRefreshToken) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err != nil {
		log.Printf("Logout failed: %v", err)
		http.Error(w, "Failed to log out", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) UpdatePassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)

	var req UpdatePasswordRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if err := utils.ValidatePassword(req.NewPassword); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	role, _ := r.Context().Value(models.ClaimsRoleKey).(string)
	vendorIDPtr, _ := r.Context().Value(models.ClaimsVendorIDKey).(*uint)
	posIDPtr, _ := r.Context().Value(models.ClaimsPosIDKey).(*uint)

	switch role {
	case "vendor":
		if req.PosID != nil {
			// Vendor updating POS password
			if vendorIDPtr == nil {
				http.Error(w, "Invalid vendor_id claim", http.StatusUnauthorized)
				return
			}

			// Check if the vendor owns the POS
			pos, err := h.service.repo.FindPosByID(ctx, *req.PosID)
			if err != nil || pos.VendorID != *vendorIDPtr {
				http.Error(w, "POS not found", http.StatusNotFound)
				return
			}

			accessToken, refreshToken, err := h.service.UpdatePosPasswordFromVendor(ctx, *req.PosID, *vendorIDPtr, req.NewPassword)
			if err != nil {
				http.Error(w, "Failed to update password", http.StatusInternalServerError)
				return
			}
			resp := loginResponse{
				AccessToken:  accessToken,
				RefreshToken: refreshToken,
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
			return
		} else {
			// Vendor updating own password
			if vendorIDPtr == nil {
				http.Error(w, "Invalid vendor_id claim", http.StatusUnauthorized)
				return
			}
			if h.limiter.RespondOnLimit(w, r, fmt.Sprintf("vendor-password:%d", *vendorIDPtr)) {
				return
			}
			accessToken, refreshToken, err := h.service.UpdateVendorPassword(ctx, *vendorIDPtr, req.CurrentPassword, req.NewPassword)
			if err != nil {
				if errors.Is(err, ErrInvalidCurrentPassword) {
					http.Error(w, err.Error(), http.StatusForbidden)
					return
				}
				http.Error(w, "Failed to update password", http.StatusInternalServerError)
				return
			}
			resp := loginResponse{
				AccessToken:  accessToken,
				RefreshToken: refreshToken,
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
	case "pos":
		// POS can only update its own password
		if posIDPtr == nil || vendorIDPtr == nil {
			http.Error(w, "Invalid pos_id claim", http.StatusUnauthorized)
			return
		}
		if h.limiter.RespondOnLimit(w, r, fmt.Sprintf("pos-password:%d", *posIDPtr)) {
			return
		}
		accessToken, refreshToken, err := h.service.UpdatePosPassword(ctx, *posIDPtr, *vendorIDPtr, req.CurrentPassword, req.NewPassword)
		if err != nil {
			if errors.Is(err, ErrInvalidCurrentPassword) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, "Failed to update password", http.StatusInternalServerError)
			return
		}
		resp := loginResponse{
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	http.Error(w, "Forbidden", http.StatusForbidden)
	io.Copy(io.Discard, r.Body)
}
