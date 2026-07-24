// Package rider implements the Rider Service: registration, login, and
// profile management.
package rider

import "time"

// Rider is the persisted rider record.
type Rider struct {
	ID           string
	Name         string
	Email        string
	PasswordHash string
	Phone        string
	CreatedAt    time.Time
}

// RegisterRequest is the payload for POST /riders/register.
type RegisterRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Phone    string `json:"phone"`
}

// LoginRequest is the payload for POST /riders/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}
