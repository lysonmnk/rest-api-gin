package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const minProductionSecretBytes = 32

var knownInsecureSecrets = []string{
	"super-secret-jwt-key-pabwe-gin-books-2026",
	"dev-change-this-jwt-secret-in-production-32chars",
	"dev-change-this-session-secret-in-production",
	"changeme",
	"secret",
}

// DBConfig menyimpan parameter koneksi database PostgreSQL dari environment.
type DBConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	DBName   string
	SSLMode  string
}

// IsReleaseMode mengembalikan true jika aplikasi berjalan pada mode produksi (GIN_MODE=release).
func IsReleaseMode() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("GIN_MODE")), "release")
}

// GetEnv membaca nilai environment variable dengan nilai bawaan jika kosong.
func GetEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func isWeakOrPlaceholderSecret(val string) bool {
	lower := strings.ToLower(strings.TrimSpace(val))
	if strings.HasPrefix(lower, "ganti-dengan-") || strings.HasPrefix(lower, "change-me") || strings.HasPrefix(lower, "dev-change-this") {
		return true
	}
	for _, weak := range knownInsecureSecrets {
		if lower == weak {
			return true
		}
	}
	return false
}

// LoadSecret membaca secret dari env var dan memvalidasi kekuatannya pada mode release.
func LoadSecret(key string) ([]byte, error) {
	val := strings.TrimSpace(os.Getenv(key))
	if IsReleaseMode() {
		if val == "" {
			return nil, fmt.Errorf("environment variable %s wajib diset saat GIN_MODE=release", key)
		}
		if len(val) < minProductionSecretBytes {
			return nil, fmt.Errorf("environment variable %s minimal %d byte pada GIN_MODE=release", key, minProductionSecretBytes)
		}
		if isWeakOrPlaceholderSecret(val) {
			return nil, fmt.Errorf("environment variable %s tidak boleh memakai secret default atau placeholder", key)
		}
		return []byte(val), nil
	}

	if val != "" {
		return []byte(val), nil
	}
	buf := make([]byte, minProductionSecretBytes)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("gagal membuat secret acak untuk %s: %w", key, err)
	}
	log.Printf("PERINGATAN: %s belum diset, memakai secret acak sementara untuk sesi dev/test", key)
	return buf, nil
}

// GetSecret membaca secret dari env var; menghentikan proses jika konfigurasi tidak aman.
func GetSecret(key string) []byte {
	secret, err := LoadSecret(key)
	if err != nil {
		log.Fatalf("%v", err)
	}
	return secret
}

// ResolveCookieSecure menentukan flag Secure cookie dengan default aman di mode release.
func ResolveCookieSecure() (bool, error) {
	raw := strings.TrimSpace(os.Getenv("COOKIE_SECURE"))
	if IsReleaseMode() {
		if raw == "" {
			return true, nil
		}
		if strings.EqualFold(raw, "true") {
			return true, nil
		}
		if strings.EqualFold(raw, "false") {
			return false, errors.New("COOKIE_SECURE=false tidak diizinkan saat GIN_MODE=release; gunakan COOKIE_SECURE=true untuk deployment HTTPS")
		}
		return false, fmt.Errorf("nilai COOKIE_SECURE tidak valid (%q); gunakan true", raw)
	}

	if raw == "" {
		return false, nil
	}
	if strings.EqualFold(raw, "true") {
		return true, nil
	}
	if strings.EqualFold(raw, "false") {
		return false, nil
	}
	return false, fmt.Errorf("nilai COOKIE_SECURE tidak valid (%q); gunakan true atau false", raw)
}

// LoadDBConfig membaca konfigurasi database dan mewajibkan DB_PASSWORD pada mode release.
func LoadDBConfig() (DBConfig, error) {
	cfg := DBConfig{
		Host:    GetEnv("DB_HOST", "localhost"),
		Port:    GetEnv("DB_PORT", "5433"),
		User:    GetEnv("DB_USER", "postgres"),
		DBName:  GetEnv("DB_NAME", "gin_books_db"),
		SSLMode: GetEnv("DB_SSLMODE", "disable"),
	}

	pwd := os.Getenv("DB_PASSWORD")
	if IsReleaseMode() {
		trimmed := strings.TrimSpace(pwd)
		if trimmed == "" {
			return DBConfig{}, errors.New("environment variable DB_PASSWORD wajib diset saat GIN_MODE=release")
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "ganti-dengan-") {
			return DBConfig{}, errors.New("environment variable DB_PASSWORD tidak boleh memakai nilai placeholder")
		}
		cfg.Password = pwd
		return cfg, nil
	}

	if pwd == "" {
		log.Println("PERINGATAN: DB_PASSWORD belum diset, memakai password bawaan development lokal")
		pwd = "postgres"
	}
	cfg.Password = pwd
	return cfg, nil
}

// NormalizeOriginStrict memvalidasi origin CORS (http/https, host valid, tanpa path/query/fragment/userinfo) dan menormalisasi huruf kecil.
func NormalizeOriginStrict(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "*" {
		return "", fmt.Errorf("origin tidak valid atau menggunakan wildcard: %q", raw)
	}
	if strings.ContainsAny(trimmed, "?#@") {
		return "", fmt.Errorf("origin tidak boleh mengandung query, fragment, atau userinfo: %q", raw)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("origin tidak dapat diparsing (%q): %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("scheme origin harus http atau https (%q)", raw)
	}
	if u.User != nil || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("origin hanya boleh berisi scheme, host, dan port opsional (%q)", raw)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("host origin wajib diisi (%q)", raw)
	}
	if p := u.Port(); p != "" {
		portNum, err := strconv.Atoi(p)
		if err != nil || portNum < 1 || portNum > 65535 {
			return "", fmt.Errorf("port origin tidak valid (%q)", raw)
		}
	}
	return scheme + "://" + strings.ToLower(u.Host), nil
}

// LoadAllowedOrigins membaca dan memvalidasi ALLOWED_ORIGINS; wajib non-empty dan tanpa wildcard pada GIN_MODE=release.
func LoadAllowedOrigins() ([]string, error) {
	raw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	if raw == "" {
		if IsReleaseMode() {
			return nil, errors.New("environment variable ALLOWED_ORIGINS wajib diset pada GIN_MODE=release (wildcard '*' tidak diizinkan)")
		}
		return nil, nil
	}

	var origins []string
	seen := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if trimmed == "*" {
			return nil, errors.New("environment variable ALLOWED_ORIGINS tidak boleh menggunakan wildcard '*'")
		}
		norm, err := NormalizeOriginStrict(trimmed)
		if err != nil {
			return nil, fmt.Errorf("environment variable ALLOWED_ORIGINS tidak valid: %w", err)
		}
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			origins = append(origins, norm)
		}
	}
	if len(origins) == 0 {
		return nil, errors.New("environment variable ALLOWED_ORIGINS tidak berisi origin yang valid")
	}
	return origins, nil
}

// LoadTrustedProxies membaca dan memvalidasi daftar IP/CIDR dari TRUSTED_PROXIES.
func LoadTrustedProxies() ([]string, error) {
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if raw == "" {
		return nil, nil
	}

	var proxies []string
	seen := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "/") {
			if _, _, err := net.ParseCIDR(trimmed); err != nil {
				return nil, fmt.Errorf("environment variable TRUSTED_PROXIES mengandung CIDR tidak valid (%q): %w", trimmed, err)
			}
		} else if ip := net.ParseIP(trimmed); ip == nil {
			return nil, fmt.Errorf("environment variable TRUSTED_PROXIES mengandung IP tidak valid (%q)", trimmed)
		}
		if _, dup := seen[trimmed]; !dup {
			seen[trimmed] = struct{}{}
			proxies = append(proxies, trimmed)
		}
	}
	if len(proxies) == 0 {
		return nil, errors.New("environment variable TRUSTED_PROXIES tidak berisi IP/CIDR yang valid")
	}
	return proxies, nil
}

// ValidateStartupConfig memverifikasi seluruh konfigurasi keamanan wajib sebelum server aktif.
func ValidateStartupConfig() error {
	if _, err := LoadSecret("JWT_SECRET"); err != nil {
		return err
	}
	if _, err := LoadSecret("SESSION_SECRET"); err != nil {
		return err
	}
	if _, err := LoadDBConfig(); err != nil {
		return err
	}
	if _, err := ResolveCookieSecure(); err != nil {
		return err
	}
	if _, err := LoadAllowedOrigins(); err != nil {
		return err
	}
	if _, err := LoadTrustedProxies(); err != nil {
		return err
	}
	return nil
}

// OpenDB menginisialisasi koneksi database PostgreSQL via GORM dan mengembalikan error jika gagal.
func OpenDB() (*gorm.DB, error) {
	cfg, err := LoadDBConfig()
	if err != nil {
		return nil, fmt.Errorf("konfigurasi database tidak valid: %w", err)
	}

	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=%s",
		cfg.Host, cfg.User, cfg.Password, cfg.DBName, cfg.Port, cfg.SSLMode)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		TranslateError: true,
	})
	if err != nil {
		return nil, fmt.Errorf("gagal membuka koneksi database PostgreSQL (%s:%s/%s): %w", cfg.Host, cfg.Port, cfg.DBName, err)
	}

	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(25)
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	}

	return db, nil
}

// ConnectDB menginisialisasi dan mengembalikan koneksi database PostgreSQL via GORM.
func ConnectDB() *gorm.DB {
	db, err := OpenDB()
	if err != nil {
		log.Fatalf("%v", err)
	}
	return db
}
