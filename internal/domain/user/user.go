// Package user describes registered users
package user

import "time"

const (
	// MaxLoginLength limits a login in characters, the database column has the same limit
	MaxLoginLength = 64
	// MaxPasswordLength limits a password in bytes, bcrypt does not accept longer ones
	MaxPasswordLength = 72
)

// ID identifies a registered user
type ID int64

// User is a registered owner of private records
type User struct {
	ID           ID
	Login        string
	PasswordHash string
	CreatedAt    time.Time
}
