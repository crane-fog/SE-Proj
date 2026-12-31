package infra

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"simple-ops/internal/openapi"
	"simple-ops/internal/platform"
)

const SessionTTL = 12 * time.Hour

type session struct {
	user    openapi.SessionUser
	expires time.Time
}
type Service struct {
	*platform.Store
	mu       sync.Mutex
	sessions map[string]session
}

func New(store *platform.Store) *Service {
	return &Service{Store: store, sessions: make(map[string]session)}
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Bootstrap returns a new password only when one had to be generated. Supplying
// a different environment variable on restart never overwrites an existing user.
func (s *Service) Bootstrap(ctx context.Context, password string) (id, generated string, err error) {
	err = s.QueryRowContext(ctx, "SELECT id FROM users WHERE role='Admin' AND status='Active' LIMIT 1").Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return
	}
	if password == "" {
		generated = randomToken()[:24]
		password = generated
	}
	if len(password) < 8 || len(password) > 72 {
		return "", "", errors.New("首次管理员密码需为 8 至 72 字节")
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if e != nil {
		return "", "", e
	}
	id = platform.ID()
	t := platform.Now()
	err = s.Tx(ctx, func(tx *sql.Tx) error {
		if _, e := tx.Exec("INSERT INTO users(id,username,password_hash,role,status,created_at,updated_at) VALUES(?,'admin',?,'Admin','Active',?,?)", id, string(hash), t, t); e != nil {
			return e
		}
		return platform.Audit(tx, id, "", "AdminCreated", "User", id, "Success", nil)
	})
	return
}

func (s *Service) Login(ctx context.Context, r openapi.CreateSessionRequest) (openapi.SessionUser, string, error) {
	var account struct{ ID, Username, Role, PasswordHash string }
	result := s.ORM.WithContext(ctx).Table("users").Select("id,username,role,password_hash").Where("username=? AND status='Active' AND role='Admin'", r.Username).Limit(1).Scan(&account)
	if result.Error != nil {
		return openapi.SessionUser{}, "", result.Error
	}
	if account.ID == "" || len(r.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(r.Password)) != nil {
		_ = s.Tx(ctx, func(tx *sql.Tx) error { return platform.Audit(tx, "", "", "Login", "Session", "", "Denied", nil) })
		return openapi.SessionUser{}, "", platform.Forbidden("用户名或密码不正确")
	}
	user := openapi.SessionUser{UserId: account.ID, Username: account.Username, Role: account.Role}
	if err := s.Tx(ctx, func(tx *sql.Tx) error {
		return platform.Audit(tx, user.UserId, "", "Login", "Session", "", "Success", nil)
	}); err != nil {
		return openapi.SessionUser{}, "", err
	}
	token := randomToken()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.sessions {
		if !now.Before(v.expires) {
			delete(s.sessions, k)
		}
	}
	s.sessions[token] = session{user, now.Add(SessionTTL)}
	return user, token, nil
}
func (s *Service) Current(token string) (openapi.SessionUser, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[token]
	if !ok || time.Now().After(v.expires) {
		delete(s.sessions, token)
		return openapi.SessionUser{}, false
	}
	return v.user, true
}
func (s *Service) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
}
