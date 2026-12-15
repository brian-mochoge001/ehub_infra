package db

import (
	"context"
	"database/sql"
)

type DBTX interface {
	ExecContext(context.Context, string, ...interface{}) (sql.Result, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
	QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...interface{}) *sql.Row
}

func New(db DBTX) *Queries {
	return &Queries{db: db}
}

type Queries struct {
	db DBTX
}

func (q *Queries) WithTx(tx *sql.Tx) *Queries {
	return &Queries{db: tx}
}

const assignRoleToUser = `INSERT INTO user_roles (user_id, role) VALUES ($1, $2) ON CONFLICT DO NOTHING`

func (q *Queries) AssignRoleToUser(ctx context.Context, arg AssignRoleToUserParams) error {
	_, err := q.db.ExecContext(ctx, assignRoleToUser, arg.UserID, arg.Role)
	return err
}

const getUserByEmail = `SELECT * FROM users WHERE email = $1`

func (q *Queries) GetUserByEmail(ctx context.Context, email string) (User, error) {
	row := q.db.QueryRowContext(ctx, getUserByEmail, email)
	var user User
	err := row.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FirstName,
		&user.LastName,
		&user.DateOfBirth,
		&user.PhoneNumber,
		&user.ProfilePictureUrl,
		&user.IsBlacklisted,
		&user.StatusNotes,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	return user, err
}

const getUserByID = `SELECT * FROM users WHERE id = $1`

func (q *Queries) GetUserByID(ctx context.Context, id string) (User, error) {
	row := q.db.QueryRowContext(ctx, getUserByID, id)
	var user User
	err := row.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FirstName,
		&user.LastName,
		&user.DateOfBirth,
		&user.PhoneNumber,
		&user.ProfilePictureUrl,
		&user.IsBlacklisted,
		&user.StatusNotes,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	return user, err
}

const updateUserName = `UPDATE users
SET first_name = $2, last_name = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *`

func (q *Queries) UpdateUserName(ctx context.Context, id, firstName string, lastName sql.NullString) (User, error) {
	row := q.db.QueryRowContext(ctx, updateUserName, id, firstName, lastName)
	var user User
	err := row.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FirstName,
		&user.LastName,
		&user.DateOfBirth,
		&user.PhoneNumber,
		&user.ProfilePictureUrl,
		&user.IsBlacklisted,
		&user.StatusNotes,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	return user, err
}

// anonymizeUser removes the personal fields while keeping the primary key and
// the retained order/financial rows that reference it. The status note is the
// deletion marker used by IsAccountDeleted.
const anonymizeUser = `UPDATE users
SET email = 'deleted+' || id || '@deleted.invalid',
    password_hash = 'deleted',
    first_name = 'Deleted',
    last_name = NULL,
    date_of_birth = NULL,
    phone_number = NULL,
    profile_picture_url = NULL,
    is_blacklisted = TRUE,
    status_notes = 'account deleted at ' || CURRENT_TIMESTAMP,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1`

func (q *Queries) AnonymizeUser(ctx context.Context, id string) error {
	_, err := q.db.ExecContext(ctx, anonymizeUser, id)
	return err
}

const deleteUserRoles = `DELETE FROM user_roles WHERE user_id = $1`

func (q *Queries) DeleteUserRoles(ctx context.Context, userID string) error {
	_, err := q.db.ExecContext(ctx, deleteUserRoles, userID)
	return err
}

const createUser = `INSERT INTO users (id, email, password_hash, first_name, last_name, date_of_birth, phone_number, profile_picture_url)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *`

func (q *Queries) CreateUser(ctx context.Context, arg CreateUserParams) (User, error) {
	row := q.db.QueryRowContext(ctx, createUser,
		arg.ID,
		arg.Email,
		arg.PasswordHash,
		arg.FirstName,
		arg.LastName,
		arg.DateOfBirth,
		arg.PhoneNumber,
		arg.ProfilePictureUrl,
	)
	var user User
	err := row.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FirstName,
		&user.LastName,
		&user.DateOfBirth,
		&user.PhoneNumber,
		&user.ProfilePictureUrl,
		&user.IsBlacklisted,
		&user.StatusNotes,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	return user, err
}
