// Package store holds all the SQL. Nothing above it writes a query, and nothing
// in it decides a rule that belongs to the task, repeat or parse packages. Every
// query is scoped to one owner, so one person can never read or change another
// person's tasks.
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const uniqueViolation = "23505"

var (
	ErrNotFound      = errors.New("not found")
	ErrEmailTaken    = errors.New("that email is already signed up")
	ErrBadLogin      = errors.New("wrong email or password")
	ErrEmptyTitle    = errors.New("a task needs a title")
	ErrKeyReused     = errors.New("that request key was used with a different request")
	ErrBadRepeat     = errors.New("the repeat rule could not be read")
	ErrNothingToUndo = errors.New("there is nothing to undo")
)

// Store is a pool of database connections plus the methods that use them.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to the database named by the URL and checks the connection.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// migrateLockKey is an arbitrary fixed key for the advisory lock that lets only
// one connection run the migrations at a time. Two processes pointed at the
// same database (the test binaries, for instance) would otherwise race on
// create table and collide in the catalog.
const migrateLockKey = 0x5343_4444 // "SCDD"

// Migrate runs every .sql file in the given filesystem in name order, on one
// held connection under an advisory lock so concurrent callers run one after
// the other. Each file is split into statements on the semicolon, which is safe
// here because the schema uses no stored functions or dollar quoting.
func (s *Store) Migrate(ctx context.Context, files fs.FS) error {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, migrateLockKey); err != nil {
		return err
	}
	defer conn.Exec(ctx, `select pg_advisory_unlock($1)`, migrateLockKey)

	for _, name := range names {
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		for _, stmt := range strings.Split(stripComments(string(body)), ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := conn.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

// stripComments drops whole-line SQL comments, so that a semicolon written
// inside a comment does not split a statement. The schema uses no inline
// comments, so this is enough.
func stripComments(sql string) string {
	var out []string
	for _, line := range strings.Split(sql, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == uniqueViolation
}

// Signup creates a user and returns the new id.
func (s *Store) Signup(ctx context.Context, email, password, timeZone string) (int64, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || len(password) < 8 {
		return 0, errors.New("email and a password of at least eight characters are needed")
	}
	if timeZone == "" {
		timeZone = "UTC"
	}
	if _, err := time.LoadLocation(timeZone); err != nil {
		return 0, fmt.Errorf("unknown time zone %q", timeZone)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.pool.QueryRow(ctx,
		`insert into users (email, password_hash, time_zone) values ($1,$2,$3) returning id`,
		email, string(hash), timeZone).Scan(&id)
	if isUnique(err) {
		return 0, ErrEmailTaken
	}
	return id, err
}

// Login checks the password and returns a fresh session token.
func (s *Store) Login(ctx context.Context, email, password string) (string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	var id int64
	var hash string
	err := s.pool.QueryRow(ctx,
		`select id, password_hash from users where email=$1`, email).Scan(&id, &hash)
	if err != nil {
		return "", ErrBadLogin
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", ErrBadLogin
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx,
		`insert into sessions (token, user_id) values ($1,$2)`, token, id)
	return token, err
}

// User is the owner behind a session token, with the time zone loaded.
type User struct {
	ID       int64
	Location *time.Location
}

// UserByToken returns the user a session token belongs to.
func (s *Store) UserByToken(ctx context.Context, token string) (User, error) {
	var u User
	var tz string
	err := s.pool.QueryRow(ctx,
		`select u.id, u.time_zone
		   from sessions s join users u on u.id = s.user_id
		  where s.token = $1`, token).Scan(&u.ID, &tz)
	if err != nil {
		return User{}, ErrNotFound
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	u.Location = loc
	return u, nil
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
