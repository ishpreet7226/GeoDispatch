// Package driver implements the Driver Service: registration, login,
// profile, and availability management.
package driver

import "time"

// Driver is the persisted driver record.
type Driver struct {
	ID           string
	Name         string
	Email        string
	PasswordHash string
	Phone        string
	VehicleType  string
	Status       string // offline | online | reserved | in_trip
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// RegisterRequest is the payload for POST /drivers/register.
type RegisterRequest struct {
	Name        string `json:"name"`
	Email       string `json:"email"`
	Password    string `json:"password"`
	Phone       string `json:"phone"`
	VehicleType string `json:"vehicle_type"`
}

// LoginRequest is the payload for POST /drivers/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// AvailabilityRequest is the payload for PATCH /drivers/availability.
type AvailabilityRequest struct {
	Status string `json:"status"`
}

// ValidStatuses are the allowed driver availability values.
var ValidStatuses = map[string]bool{
	"online":   true,
	"offline":  true,
	"reserved": true,
	"in_trip":  true,
}
