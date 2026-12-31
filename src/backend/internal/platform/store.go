package platform

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gofrs/flock"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"simple-ops/database"
)

// Store is shared by the HTTP layer and scheduler. Only one control plane may
// recover this database. Process death releases the OS lock, not the evidence.
type Store struct {
	*sql.DB
	ORM     *gorm.DB
	lock    *flock.Flock
	aead    cipher.AEAD
	lastLLM atomic.Int64
}

func Open(ctx context.Context, dataDir string, encodedKey string) (*Store, error) {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(dir, "simple-ops.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("已有控制面进程在使用此数据目录")
	}
	s := &Store{lock: lock}
	success := false
	defer func() {
		if !success {
			s.Close()
		}
	}()
	dbPath := filepath.Join(dir, "simple-ops.db")
	_, statErr := os.Stat(dbPath)
	s.aead, err = loadKey(dir, encodedKey, errors.Is(statErr, os.ErrNotExist))
	if err != nil {
		return nil, err
	}
	path := filepath.ToSlash(dbPath)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path}
	// Pragmas other than journal_mode are per connection. Set them in the DSN.
	dsn := uri.String() + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=recursive_triggers(ON)&_txlock=immediate"
	s.ORM, err = gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		return nil, err
	}
	s.DB, err = s.ORM.DB()
	if err != nil {
		return nil, err
	}
	s.SetMaxOpenConns(12)
	s.SetMaxIdleConns(6)
	var mode string
	if err = s.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return nil, err
	}
	if mode != "wal" {
		return nil, fmt.Errorf("SQLite WAL unavailable: %s", mode)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, s.DB, mustMigrations())
	if err != nil {
		return nil, err
	}
	if _, err = provider.Up(ctx); err != nil {
		return nil, fmt.Errorf("migration: %w", err)
	}
	var blob []byte
	err = s.QueryRowContext(ctx, "SELECT ciphertext FROM credentials LIMIT 1").Scan(&blob)
	if err == nil {
		if _, err = s.Unseal(blob); err != nil {
			return nil, errors.New("无法解密凭据，请确认主密钥与数据库匹配")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	success = true
	return s, nil
}

func mustMigrations() fs.FS {
	m, err := fs.Sub(database.FS, "migrations")
	if err != nil {
		panic(err)
	}
	return m
}

func (s *Store) Close() error {
	var err error
	if s.DB != nil {
		err = s.DB.Close()
	}
	if s.lock != nil {
		err = errors.Join(err, s.lock.Unlock())
	}
	return err
}

func loadKey(dir, encoded string, fresh bool) (cipher.AEAD, error) {
	var key []byte
	var err error
	if encoded != "" {
		key, err = base64.StdEncoding.DecodeString(encoded)
	} else {
		path := filepath.Join(dir, "master.key")
		key, err = os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) && fresh {
			key = make([]byte, 32)
			if _, err = rand.Read(key); err != nil {
				return nil, err
			}
			f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return nil, e
			}
			_, err = f.Write(key)
			err = errors.Join(err, f.Sync(), f.Close())
		}
	}
	if err != nil || len(key) != 32 {
		return nil, errors.New("需要 32 字节的 master.key 或 Base64 编码的 SIMPLE_OPS_MASTER_KEY")
	}
	derived, err := hkdf.Key(sha256.New, key, nil, "credentials/v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (s *Store) Seal(plain []byte) ([]byte, error) {
	return s.aead.Seal(nil, nil, plain, []byte("credentials:v1")), nil
}
func (s *Store) Unseal(blob []byte) ([]byte, error) {
	return s.aead.Open(nil, nil, blob, []byte("credentials:v1"))
}

func (s *Store) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func ID() string { return uuid.NewString() }
func Now() int64 { return time.Now().UnixMilli() }
func JSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("invalid internal JSON value")
	}
	return string(b)
}

type Fault struct {
	Code    int
	Message string
	Issues  any
}

func (e *Fault) Error() string           { return e.Message }
func Bad(m string) error                 { return &Fault{Code: 400, Message: m} }
func Invalid(m string, issues any) error { return &Fault{400, m, issues} }
func Forbidden(m string) error           { return &Fault{Code: 403, Message: m} }
func NotFound(m string) error            { return &Fault{Code: 404, Message: m} }

func Audit(tx *sql.Tx, actor, requestID, action, targetType, targetID, outcome string, detail any) error {
	if detail == nil {
		detail = struct{}{}
	}
	_, err := tx.Exec(`INSERT INTO audit_logs(id,actor_id,request_id,action_type,target_type,target_id,outcome,detail_json,created_at)
 VALUES(?,nullif(?,''),nullif(?,''),?,?,nullif(?,''),?,?,?)`, ID(), actor, requestID, action, targetType, targetID, outcome, JSON(detail), Now())
	return err
}

func Enqueue(tx *sql.Tx, kind, key string, payload any) error {
	t := Now()
	_, err := tx.Exec(`INSERT INTO outbox_tasks(id,kind,dedup_key,payload_json,available_at,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(dedup_key) DO NOTHING`, ID(), kind, key, JSON(payload), t, t, t)
	return err
}
