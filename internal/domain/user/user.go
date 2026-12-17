// Package user describes registered users
package user

import "time"

// ID identifies a registered user
type ID int64

// User is a registered owner of private records
type User struct {
	ID           ID
	Login        string
	PasswordHash string
	CreatedAt    time.Time
}
