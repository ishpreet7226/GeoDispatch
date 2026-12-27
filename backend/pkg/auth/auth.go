// Package auth provides shared JWT generation and validation for all
// GeoDispatch services.
package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ErrInvalidToken is returned when a token fails validation.
var ErrInvalidToken = errors.New("invalid token")

// Claims are the custom JWT claims used across GeoDispatch services.
type Claims struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"` // "driver" | "rider"
	jwt.RegisteredClaims
}

// Manager generates and validates JWTs using a shared secret.
type Manager struct {
	secret []byte
	expiry time.Duration
}

// NewManager returns a Manager using the given signing secret and token
// expiry duration.
func NewManager(secret string, expiry time.Duration) *Manager {
	return &Manager{secret: []byte(secret), expiry: expiry}
}

// GenerateToken creates a signed JWT for the given user ID and role,
// returning the token string and its expiry time.
func (m *Manager) GenerateToken(userID, role string) (string, time.Time, error) {
	expiresAt := time.Now().Add(m.expiry)
	claims := Claims{
		UserID: userID,
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, expiresAt, nil
}

// ValidateToken parses and validates a JWT, returning its claims.
func (m *Manager) ValidateToken(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidToken
		}
		return m.secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, ErrInvalidToken
	}
	if !token.Valid || claims.UserID == "" || (claims.Role != "driver" && claims.Role != "rider") {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
