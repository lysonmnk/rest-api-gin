package middleware

import (
	"errors"
	"log"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/lysonmnk/rest-api-gin/config"
	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
	"golang.org/x/crypto/bcrypt"
)

var jwtSecret = config.GetSecret("JWT_SECRET")

// JWTClaims menyimpan payload identitas pengguna beserta versi token untuk revokasi.
type JWTClaims struct {
	UserID       uint   `json:"user_id"`
	Username     string `json:"username"`
	FullName     string `json:"full_name"`
	Role         string `json:"role"`
	TokenVersion int    `json:"token_version"`
	jwt.RegisteredClaims
}

// EffectiveTokenVersion menormalkan token_version awal menjadi >= 1.
func EffectiveTokenVersion(v int) int {
	if v <= 0 {
		return 1
	}
	return v
}

// HashPassword mengenkripsi password plain text menggunakan Bcrypt.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

// CheckPasswordHash memverifikasi apakah plain password cocok dengan hash Bcrypt.
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// GenerateToken membuat token JWT bertanda tangan digital.
func GenerateToken(user models.User) (string, error) {
	claims := JWTClaims{
		UserID:       user.ID,
		Username:     user.Username,
		FullName:     user.FullName,
		Role:         user.Role,
		TokenVersion: EffectiveTokenVersion(user.TokenVersion),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

// ParseToken memvalidasi keabsahan token JWT (khusus HS256 dan wajib memiliki exp) dan mengembalikan klaimnya.
func ParseToken(tokenStr string) (*JWTClaims, error) {
	token, err := jwt.ParseWithClaims(
		tokenStr,
		&JWTClaims{},
		func(token *jwt.Token) (interface{}, error) {
			if token.Method == nil || token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, errors.New("metode signing tidak valid")
			}
			return jwtSecret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}
	if claims, ok := token.Claims.(*JWTClaims); ok && token.Valid {
		return claims, nil
	}
	return nil, errors.New("token tidak valid")
}

// AuthCleanup menandai cookie autentikasi yang perlu dibersihkan karena invalid atau sudah dicabut.
type AuthCleanup struct {
	ClearSession    bool
	ClearAuthCookie bool
}

var (
	errAuthMissing    = errors.New("Akses ditolak: silakan login terlebih dahulu")
	errTokenInvalid   = errors.New("Sesi login tidak valid atau telah kedaluwarsa")
	errSessionRevoked = errors.New("Sesi login tidak valid atau telah dicabut")
	errAuthConfig     = errors.New("Konfigurasi autentikasi tidak valid")
)

func extractPositiveUint(raw any) (uint, bool) {
	switch v := raw.(type) {
	case uint:
		return v, v > 0
	case uint64:
		if v == 0 || v > uint64(^uint(0)) {
			return 0, false
		}
		return uint(v), true
	case uint32:
		return uint(v), v > 0
	case int:
		if v <= 0 {
			return 0, false
		}
		return uint(v), true
	case int64:
		if v <= 0 || uint64(v) > uint64(^uint(0)) {
			return 0, false
		}
		return uint(v), true
	case int32:
		if v <= 0 {
			return 0, false
		}
		return uint(v), true
	default:
		return 0, false
	}
}

func extractPositiveInt(raw any) (int, bool) {
	switch v := raw.(type) {
	case int:
		return v, v > 0
	case int64:
		if v <= 0 || v > int64(^uint(0)>>1) {
			return 0, false
		}
		return int(v), true
	case int32:
		return int(v), v > 0
	case uint:
		if v == 0 || uint64(v) > uint64(^uint(0)>>1) {
			return 0, false
		}
		return int(v), true
	case uint64:
		if v == 0 || v > uint64(^uint(0)>>1) {
			return 0, false
		}
		return int(v), true
	case uint32:
		return int(v), v > 0
	default:
		return 0, false
	}
}

func validateJWTUser(tokenStr string, userRepo repository.UserRepository) (*models.User, int, error) {
	claims, err := ParseToken(tokenStr)
	if err != nil {
		return nil, http.StatusUnauthorized, errTokenInvalid
	}
	uname := strings.TrimSpace(claims.Username)
	if claims.UserID == 0 || uname == "" {
		return nil, http.StatusUnauthorized, errSessionRevoked
	}
	user, err := userRepo.FindByUsername(uname)
	if err != nil || user == nil || user.ID != claims.UserID || EffectiveTokenVersion(user.TokenVersion) != EffectiveTokenVersion(claims.TokenVersion) {
		return nil, http.StatusUnauthorized, errSessionRevoked
	}
	return user, http.StatusOK, nil
}

// AuthenticateRequest memvalidasi session, cookie auth_token, atau Bearer token (bila allowBearer) terhadap database.
func AuthenticateRequest(c *gin.Context, userRepo repository.UserRepository, allowBearer bool) (*models.User, AuthCleanup, int, error) {
	var cleanup AuthCleanup
	if userRepo == nil {
		return nil, cleanup, http.StatusInternalServerError, errAuthConfig
	}

	// 1. Cek dari Gin Session
	session := sessions.Default(c)
	rawUID := session.Get("user_id")
	rawUname := session.Get("username")
	rawTV := session.Get("token_version")
	if rawUID != nil || rawUname != nil || rawTV != nil {
		uid, uidOK := extractPositiveUint(rawUID)
		uname, unameOK := rawUname.(string)
		uname = strings.TrimSpace(uname)
		tv, tvOK := extractPositiveInt(rawTV)
		if uidOK && unameOK && uname != "" && tvOK {
			user, err := userRepo.FindByUsername(uname)
			if err == nil && user != nil && user.ID == uid && EffectiveTokenVersion(user.TokenVersion) == tv {
				return user, cleanup, http.StatusOK, nil
			}
		}
		cleanup.ClearSession = true
		if cookie, err := c.Cookie("auth_token"); err == nil && cookie != "" {
			if _, _, err := validateJWTUser(cookie, userRepo); err != nil {
				cleanup.ClearAuthCookie = true
			}
		}
		return nil, cleanup, http.StatusUnauthorized, errSessionRevoked
	}

	// 2. Cek dari Cookie auth_token
	if cookie, err := c.Cookie("auth_token"); err == nil && cookie != "" {
		user, status, err := validateJWTUser(cookie, userRepo)
		if err != nil {
			cleanup.ClearAuthCookie = true
			return nil, cleanup, status, err
		}
		return user, cleanup, http.StatusOK, nil
	}

	// 3. Cek dari Authorization: Bearer <token> (khusus jalur API non-browser)
	if allowBearer {
		authHeader := c.GetHeader("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			if tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer ")); tokenStr != "" {
				user, status, err := validateJWTUser(tokenStr, userRepo)
				if err != nil {
					return nil, cleanup, status, err
				}
				return user, cleanup, http.StatusOK, nil
			}
		}
	}

	return nil, cleanup, http.StatusUnauthorized, errAuthMissing
}

// AuthRequired memverifikasi Session atau JWT serta mencocokkan ID, status & token_version aktif di userRepo.
func AuthRequired(userRepo repository.UserRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, _, status, err := AuthenticateRequest(c, userRepo, true)
		if err != nil {
			c.JSON(status, gin.H{
				"status":  "error",
				"message": err.Error(),
			})
			c.Abort()
			return
		}

		c.Set("userID", user.ID)
		c.Set("username", user.Username)
		c.Set("fullName", user.FullName)
		c.Set("role", user.Role)
		c.Next()
	}
}

// IsAdminRole memeriksa apakah role pengguna memiliki hak akses pengelola katalog.
func IsAdminRole(role string) bool {
	r := strings.ToLower(strings.TrimSpace(role))
	return r == "admin" || r == "administrator"
}

// AdminRequired membatasi rute mutasi katalog agar hanya dapat diakses oleh Admin/Administrator.
func AdminRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !IsAdminRole(c.GetString("role")) {
			c.JSON(http.StatusForbidden, gin.H{
				"status":  "error",
				"message": "Akses ditolak: fitur ini khusus Administrator",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

const (
	// DefaultRateLimitMaxBuckets membatasi jumlah IP bucket per instance limiter (~<1 MB RAM) untuk mencegah growth tanpa batas.
	DefaultRateLimitMaxBuckets = 4096
	maxRetryAfterSeconds       = 86400
)

// CalculateRetryAfterSeconds menghitung nilai header Retry-After dalam detik integer (>= 1).
func CalculateRetryAfterSeconds(remaining time.Duration) int {
	if remaining <= 0 {
		return 1
	}
	secs := math.Ceil(remaining.Seconds())
	if secs < 1 {
		return 1
	}
	if secs > maxRetryAfterSeconds {
		return maxRetryAfterSeconds
	}
	return int(secs)
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

type rateLimitStore struct {
	mu              sync.Mutex
	maxRequests     int
	window          time.Duration
	maxBuckets      int
	cleanupInterval time.Duration
	lastCleanup     time.Time
	buckets         map[string]*rateBucket
}

func newRateLimitStore(maxRequests int, window time.Duration, maxBuckets int) *rateLimitStore {
	cleanupInterval := window
	if cleanupInterval > 30*time.Second {
		cleanupInterval = 30 * time.Second
	}
	return &rateLimitStore{
		maxRequests:     maxRequests,
		window:          window,
		maxBuckets:      maxBuckets,
		cleanupInterval: cleanupInterval,
		buckets:         make(map[string]*rateBucket),
	}
}

func (s *rateLimitStore) sweepExpiredLocked(now time.Time) {
	for k, b := range s.buckets {
		if now.After(b.resetAt) {
			delete(s.buckets, k)
		}
	}
	s.lastCleanup = now
}

func (s *rateLimitStore) allow(ip string, now time.Time) (bool, int) {
	if s.maxRequests <= 0 || s.window <= 0 || s.maxBuckets <= 0 {
		return false, 1
	}
	trimmedIP := strings.TrimSpace(ip)
	if trimmedIP == "" || net.ParseIP(trimmedIP) == nil {
		return false, CalculateRetryAfterSeconds(s.window)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lastCleanup.IsZero() {
		s.lastCleanup = now
	} else if now.Sub(s.lastCleanup) >= s.cleanupInterval {
		s.sweepExpiredLocked(now)
	}

	b, exists := s.buckets[trimmedIP]
	if exists {
		if now.After(b.resetAt) {
			b.count = 0
			b.resetAt = now.Add(s.window)
		}
		b.count++
		allowed := b.count <= s.maxRequests
		return allowed, CalculateRetryAfterSeconds(b.resetAt.Sub(now))
	}

	if len(s.buckets) >= s.maxBuckets {
		s.sweepExpiredLocked(now)
		if len(s.buckets) >= s.maxBuckets {
			minRem := s.window
			for _, eb := range s.buckets {
				if rem := eb.resetAt.Sub(now); rem > 0 && rem < minRem {
					minRem = rem
				}
			}
			return false, CalculateRetryAfterSeconds(minRem)
		}
	}

	s.buckets[trimmedIP] = &rateBucket{
		count:   1,
		resetAt: now.Add(s.window),
	}
	return true, CalculateRetryAfterSeconds(s.window)
}

// RateLimitMiddleware membatasi jumlah request per IP dalam jendela waktu tertentu (fixed-window per instance server).
func RateLimitMiddleware(maxRequests int, window time.Duration) gin.HandlerFunc {
	if maxRequests <= 0 || window <= 0 {
		log.Printf("PERINGATAN: konfigurasi RateLimitMiddleware tidak valid (maxRequests=%d, window=%v); menerapkan fail-closed", maxRequests, window)
	}
	store := newRateLimitStore(maxRequests, window, DefaultRateLimitMaxBuckets)

	return func(c *gin.Context) {
		allowed, retryAfterSecs := store.allow(c.ClientIP(), time.Now())
		if !allowed {
			c.Header("Retry-After", strconv.Itoa(retryAfterSecs))
			c.JSON(http.StatusTooManyRequests, gin.H{
				"status":  "error",
				"message": "Terlalu banyak percobaan. Silakan coba beberapa saat lagi",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

const (
	corsAllowMethodsHeader = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
	corsAllowHeadersHeader = "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, Accept, Origin, Cache-Control, X-Requested-With"
)

var (
	corsAllowedMethods = map[string]struct{}{
		http.MethodGet:     {},
		http.MethodPost:    {},
		http.MethodPut:     {},
		http.MethodPatch:   {},
		http.MethodDelete:  {},
		http.MethodOptions: {},
	}
	corsAllowedHeaders = map[string]struct{}{
		"content-type":     {},
		"content-length":   {},
		"accept-encoding":  {},
		"x-csrf-token":     {},
		"authorization":    {},
		"accept":           {},
		"origin":           {},
		"cache-control":    {},
		"x-requested-with": {},
	}
)

func appendVaryToken(h http.Header, token string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}

// CORSMiddleware menerapkan exact origin allowlist dari ALLOWED_ORIGINS tanpa wildcard fallback dan memvalidasi preflight OPTIONS.
func CORSMiddleware() gin.HandlerFunc {
	origins, err := config.LoadAllowedOrigins()
	if err != nil {
		log.Printf("PERINGATAN: konfigurasi ALLOWED_ORIGINS tidak valid (%v); akses CORS lintas-origin dinonaktifkan", err)
		origins = nil
	}
	allowedSet := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		allowedSet[o] = struct{}{}
	}

	return func(c *gin.Context) {
		if len(allowedSet) > 0 {
			appendVaryToken(c.Writer.Header(), "Origin")
		}

		rawOrigin := strings.TrimSpace(c.GetHeader("Origin"))
		var matchedOrigin string
		isAllowed := false
		if rawOrigin != "" && len(allowedSet) > 0 {
			if norm, err := config.NormalizeOriginStrict(rawOrigin); err == nil {
				if _, ok := allowedSet[norm]; ok {
					matchedOrigin = norm
					isAllowed = true
				}
			}
		}

		if c.Request.Method == http.MethodOptions {
			if rawOrigin != "" {
				if !isAllowed {
					c.AbortWithStatus(http.StatusForbidden)
					return
				}
				reqMethod := strings.ToUpper(strings.TrimSpace(c.GetHeader("Access-Control-Request-Method")))
				if _, ok := corsAllowedMethods[reqMethod]; !ok {
					c.AbortWithStatus(http.StatusForbidden)
					return
				}
				if reqHeaders := strings.TrimSpace(c.GetHeader("Access-Control-Request-Headers")); reqHeaders != "" {
					for _, h := range strings.Split(reqHeaders, ",") {
						trimmed := strings.ToLower(strings.TrimSpace(h))
						if trimmed == "" {
							continue
						}
						if _, ok := corsAllowedHeaders[trimmed]; !ok {
							c.AbortWithStatus(http.StatusForbidden)
							return
						}
					}
				}
				c.Writer.Header().Set("Access-Control-Allow-Origin", matchedOrigin)
				c.Writer.Header().Set("Access-Control-Allow-Methods", corsAllowMethodsHeader)
				c.Writer.Header().Set("Access-Control-Allow-Headers", corsAllowHeadersHeader)
				c.Writer.Header().Set("Access-Control-Max-Age", "600")
			}
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		if isAllowed {
			c.Writer.Header().Set("Access-Control-Allow-Origin", matchedOrigin)
			c.Writer.Header().Set("Access-Control-Expose-Headers", "Retry-After")
		}
		c.Next()
	}
}

const (
	cspHeader               = "default-src 'self'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; style-src-attr 'none'; font-src 'self' https://fonts.gstatic.com; img-src 'self' data: blob:; frame-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	permissionsPolicyHeader = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), bluetooth=(), accelerometer=(), gyroscope=(), magnetometer=(), fullscreen=()"
)

// IsHTTPSRequest memeriksa apakah request menggunakan HTTPS langsung atau berasal dari trusted proxy dengan X-Forwarded-Proto: https.
func IsHTTPSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return IsTrustedProxyRequest(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// RequestInfo menambahkan header keamanan termasuk HSTS (khusus HTTPS tepercaya), Permissions-Policy, dan CSP serta mencatat log request/status.
func RequestInfo() gin.HandlerFunc {
	return func(c *gin.Context) {
		if IsHTTPSRequest(c.Request) {
			c.Writer.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		c.Writer.Header().Set("X-Content-Type-Options", "nosniff")
		c.Writer.Header().Set("X-Frame-Options", "DENY")
		c.Writer.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Writer.Header().Set("Permissions-Policy", permissionsPolicyHeader)
		c.Writer.Header().Set("Content-Security-Policy", cspHeader)
		log.Println("Request:", c.Request.Method, c.Request.URL.Path)
		c.Next()
		log.Println("Status:", c.Writer.Status())
	}
}
