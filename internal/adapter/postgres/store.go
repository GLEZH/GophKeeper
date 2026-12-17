package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const operationTimeout = 3 * time.Second

// Store keeps users and their encrypted records
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a store on top of a connection pool
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// CreateUser stores a new user
func (s *Store) CreateUser(ctx context.Context, login, passwordHash string) (user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	created := user.User{Login: login, PasswordHash: passwordHash}
	err := s.pool.QueryRow(ctx, `INSERT INTO users (login, password_hash) VALUES ($1, $2) RETURNING id, created_at`, login, passwordHash).Scan(&created.ID, &created.CreatedAt)
	if err != nil {
		if uniqueViolation(err) {
			return user.User{}, user.ErrLoginTaken
		}
		return user.User{}, fmt.Errorf("insert user: %w", err)
	}
	return created, nil
}

// FindByLogin returns a user by login
func (s *Store) FindByLogin(ctx context.Context, login string) (user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	var found user.User
	err := s.pool.QueryRow(ctx, `SELECT id, login, password_hash, created_at FROM users WHERE login = $1`, login).Scan(&found.ID, &found.Login, &found.PasswordHash, &found.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return user.User{}, user.ErrNotFound
	}
	if err != nil {
		return user.User{}, fmt.Errorf("find user: %w", err)
	}
	return found, nil
}

// Save creates a record when version is zero or replaces the payload of the given version
//
// The returned record has the new version and revision and no payload
func (s *Store) Save(ctx context.Context, userID user.ID, id record.ID, payload []byte, version int64) (record.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return record.Record{}, fmt.Errorf("begin save record: %w", err)
	}
	defer tx.Rollback(ctx)

	revision, err := nextRevision(ctx, tx, userID)
	if err != nil {
		return record.Record{}, err
	}
	saved, err := findRecord(ctx, tx, userID, id)
	switch {
	case errors.Is(err, record.ErrNotFound) && version == 0:
		err = tx.QueryRow(ctx, `INSERT INTO records (user_id, id, payload, version, revision) VALUES ($1, $2::uuid, $3, 1, $4) RETURNING version, updated_at`, userID, id.String(), payload, revision).Scan(&saved.Version, &saved.UpdatedAt)
	case err != nil:
		return record.Record{}, err
	case saved.Deleted || saved.Version != version:
		return record.Record{}, record.ErrVersionConflict
	default:
		err = tx.QueryRow(ctx, `UPDATE records SET payload = $3, version = version + 1, revision = $4, updated_at = now() WHERE user_id = $1 AND id = $2::uuid RETURNING version, updated_at`, userID, id.String(), payload, revision).Scan(&saved.Version, &saved.UpdatedAt)
	}
	if err != nil {
		return record.Record{}, fmt.Errorf("save record: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return record.Record{}, fmt.Errorf("commit save record: %w", err)
	}
	saved.ID, saved.UserID, saved.Revision = id, userID, revision
	return saved, nil
}

// Delete replaces the payload of the given version with a deletion mark
//
// Deleting an already deleted record returns its current state
func (s *Store) Delete(ctx context.Context, userID user.ID, id record.ID, version int64) (record.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return record.Record{}, fmt.Errorf("begin delete record: %w", err)
	}
	defer tx.Rollback(ctx)

	revision, err := nextRevision(ctx, tx, userID)
	if err != nil {
		return record.Record{}, err
	}
	deleted, err := findRecord(ctx, tx, userID, id)
	if err != nil {
		return record.Record{}, err
	}
	if deleted.Deleted {
		return deleted, nil
	}
	if deleted.Version != version {
		return record.Record{}, record.ErrVersionConflict
	}
	err = tx.QueryRow(ctx, `UPDATE records SET payload = '', version = version + 1, revision = $3, is_deleted = TRUE, updated_at = now() WHERE user_id = $1 AND id = $2::uuid RETURNING version, updated_at`, userID, id.String(), revision).Scan(&deleted.Version, &deleted.UpdatedAt)
	if err != nil {
		return record.Record{}, fmt.Errorf("delete record: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return record.Record{}, fmt.Errorf("commit delete record: %w", err)
	}
	deleted.Revision, deleted.Deleted = revision, true
	return deleted, nil
}

// Get returns a record with its payload
func (s *Store) Get(ctx context.Context, userID user.ID, id record.ID) (record.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	found := record.Record{ID: id, UserID: userID}
	err := s.pool.QueryRow(ctx, `SELECT payload, version, revision, is_deleted, updated_at FROM records WHERE user_id = $1 AND id = $2::uuid`, userID, id.String()).Scan(&found.Payload, &found.Version, &found.Revision, &found.Deleted, &found.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return record.Record{}, record.ErrNotFound
	}
	if err != nil {
		return record.Record{}, fmt.Errorf("get record: %w", err)
	}
	return found, nil
}

// Changes returns the records changed after the given revision without payloads and the current revision of the user
func (s *Store) Changes(ctx context.Context, userID user.ID, since int64) ([]record.Record, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	// The revision is read first: a change committed in between is listed again by the next call instead of being skipped
	var revision int64
	err := s.pool.QueryRow(ctx, `SELECT revision FROM users WHERE id = $1`, userID).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, user.ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("get revision: %w", err)
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text, version, revision, is_deleted, updated_at FROM records WHERE user_id = $1 AND revision > $2 ORDER BY revision`, userID, since)
	if err != nil {
		return nil, 0, fmt.Errorf("list changes: %w", err)
	}
	defer rows.Close()
	items := make([]record.Record, 0)
	for rows.Next() {
		item := record.Record{UserID: userID}
		var id string
		if err = rows.Scan(&id, &item.Version, &item.Revision, &item.Deleted, &item.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan change: %w", err)
		}
		item.ID = record.ID(id)
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("read changes: %w", err)
	}
	return items, revision, nil
}

// nextRevision advances the revision of a user
//
// The updated row stays locked until the transaction ends, so changes of one
// user are applied one by one and their revisions are committed in order
func nextRevision(ctx context.Context, tx pgx.Tx, userID user.ID) (int64, error) {
	var revision int64
	err := tx.QueryRow(ctx, `UPDATE users SET revision = revision + 1 WHERE id = $1 RETURNING revision`, userID).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("lock user: %w", user.ErrNotFound)
	}
	if err != nil {
		return 0, fmt.Errorf("lock user: %w", err)
	}
	return revision, nil
}

func findRecord(ctx context.Context, tx pgx.Tx, userID user.ID, id record.ID) (record.Record, error) {
	found := record.Record{ID: id, UserID: userID}
	err := tx.QueryRow(ctx, `SELECT version, revision, is_deleted, updated_at FROM records WHERE user_id = $1 AND id = $2::uuid`, userID, id.String()).Scan(&found.Version, &found.Revision, &found.Deleted, &found.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return found, record.ErrNotFound
	}
	if err != nil {
		return record.Record{}, fmt.Errorf("find record: %w", err)
	}
	return found, nil
}

func uniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation
}
