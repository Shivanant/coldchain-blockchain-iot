package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type ctxKey string

const (
	ctxRole ctxKey = "role"
	ctxUser ctxKey = "user"
)

// account is a seeded demo login mapped to a Fabric role identity.
type account struct {
	password string
	role     string
}

// seededAccounts are the demo logins (prototype only). The "developer" role is
// a demo super-role: it passes every API role gate, and the backend maps it to
// the canonical Fabric identity required by each chaincode function.
var seededAccounts = map[string]account{
	"seller":  {password: "seller123", role: "seller"},
	"shipper": {password: "shipper123", role: "shipper"},
	"auditor": {password: "auditor123", role: "user"},
	"dev":     {password: "dev123", role: "developer"},
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token string `json:"token"`
	Role  string `json:"role"`
	User  string `json:"user"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid body")
		return
	}
	acct, ok := seededAccounts[req.Username]
	if !ok || acct.password != req.Password {
		httpError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	claims := jwt.MapClaims{
		"sub":  req.Username,
		"role": acct.role,
		"exp":  time.Now().Add(12 * time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		httpError(w, http.StatusInternalServerError, "token error")
		return
	}
	writeJSON(w, http.StatusOK, loginResponse{Token: signed, Role: acct.role, User: req.Username})
}

// authMiddleware validates the JWT and injects role + user into the context.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		if !strings.HasPrefix(authz, "Bearer ") {
			httpError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		raw := strings.TrimPrefix(authz, "Bearer ")
		tok, err := jwt.Parse(raw, func(t *jwt.Token) (interface{}, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, jwt.ErrSignatureInvalid
			}
			return []byte(s.cfg.JWTSecret), nil
		})
		if err != nil || !tok.Valid {
			httpError(w, http.StatusUnauthorized, "invalid token")
			return
		}
		claims, ok := tok.Claims.(jwt.MapClaims)
		if !ok {
			httpError(w, http.StatusUnauthorized, "invalid claims")
			return
		}
		role, _ := claims["role"].(string)
		user, _ := claims["sub"].(string)
		ctx := context.WithValue(r.Context(), ctxRole, role)
		ctx = context.WithValue(ctx, ctxUser, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireRole rejects callers whose role is not in the allowed set.
func requireRole(allowed ...string) func(http.Handler) http.Handler {
	allowedSet := map[string]bool{}
	for _, a := range allowed {
		allowedSet[a] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role, _ := r.Context().Value(ctxRole).(string)
			if role != "developer" && !allowedSet[role] { // developer = demo super-role
				httpError(w, http.StatusForbidden, "role not permitted")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func roleFrom(r *http.Request) string {
	role, _ := r.Context().Value(ctxRole).(string)
	return role
}

// effRole maps the demo "developer" super-role to the canonical role a given
// chaincode function expects (the chain enforces RBAC via cert attributes).
func effRole(r *http.Request, canonical string) string {
	role := roleFrom(r)
	if role == "developer" {
		return canonical
	}
	return role
}
