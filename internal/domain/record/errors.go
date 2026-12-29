package record

import "errors"

var (
	// ErrInvalidID reports a record ID that is not a UUID
	ErrInvalidID = errors.New("invalid record id")
	// ErrInvalidVersion reports a negative or missing record version
	ErrInvalidVersion = errors.New("invalid record version")
	// ErrInvalidRevision reports a negative revision
	ErrInvalidRevision = errors.New("invalid revision")
	// ErrEmptyPayload reports a record without data
	ErrEmptyPayload = errors.New("record payload is empty")
	// ErrPayloadTooLarge reports a payload above MaxPayloadSize
	ErrPayloadTooLarge = errors.New("record payload is too large")
	// ErrNotFound reports a missing record
	ErrNotFound = errors.New("record not found")
	// ErrVersionConflict reports a change based on an outdated record version
	ErrVersionConflict = errors.New("record version conflict")
)
