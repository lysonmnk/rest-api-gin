package middleware

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/lysonmnk/rest-api-gin/models"
	"gorm.io/gorm"
)

type stubUserRepo struct {
	mu    sync.Mutex
	users map[string]models.User
}

func (s *stubUserRepo) FindByUsername(username string) (*models.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	cp := u
	return &cp, nil
}

func (s *stubUserRepo) Create(user *models.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[user.Username] = *user
	return nil
}

func (s *stubUserRepo) Update(user *models.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[user.Username] = *user
	return nil
}

func signCustomJWT(t *testing.T, method jwt.SigningMethod, claims jwt.Claims, secret any) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	s, err := tok.SignedString(secret)
	if err != nil {
		t.Fatalf("gagal menandatangani token uji: %v", err)
	}
	return s
}

func TestParseToken_StrictHS256AndExpirationRequired(t *testing.T) {
	now := time.Now()
	validClaims := JWTClaims{
		UserID:       10,
		Username:     "alice",
		FullName:     "Alice",
		Role:         models.RoleUser,
		TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(1 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}

	// 1. HS256 valid dengan exp diterima
	validTok := signCustomJWT(t, jwt.SigningMethodHS256, validClaims, jwtSecret)
	parsed, err := ParseToken(validTok)
	if err != nil || parsed == nil || parsed.UserID != 10 {
		t.Fatalf("token HS256 valid seharusnya diterima, got err=%v parsed=%+v", err, parsed)
	}

	// 2. HS384 ditolak meski memakai jwtSecret sama
	hs384Tok := signCustomJWT(t, jwt.SigningMethodHS384, validClaims, jwtSecret)
	if _, err := ParseToken(hs384Tok); err == nil {
		t.Fatalf("token HS384 harus ditolak")
	}

	// 3. HS512 ditolak meski memakai jwtSecret sama
	hs512Tok := signCustomJWT(t, jwt.SigningMethodHS512, validClaims, jwtSecret)
	if _, err := ParseToken(hs512Tok); err == nil {
		t.Fatalf("token HS512 harus ditolak")
	}

	// 4. alg=none ditolak
	noneTok := signCustomJWT(t, jwt.SigningMethodNone, validClaims, jwt.UnsafeAllowNoneSignatureType)
	if _, err := ParseToken(noneTok); err == nil {
		t.Fatalf("token alg=none harus ditolak")
	}

	// 4b. alg=RS256 (non-HMAC) ditolak
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gagal membuat kunci RSA uji: %v", err)
	}
	rs256Tok := signCustomJWT(t, jwt.SigningMethodRS256, validClaims, rsaKey)
	if _, err := ParseToken(rs256Tok); err == nil {
		t.Fatalf("token alg=RS256 harus ditolak")
	}

	// 5. Tanpa exp ditolak meski HS256 dan bertanda tangan valid
	noExpClaims := jwt.MapClaims{
		"user_id":       10,
		"username":      "alice",
		"role":          models.RoleUser,
		"token_version": 1,
		"iat":           now.Unix(),
	}
	noExpTok := signCustomJWT(t, jwt.SigningMethodHS256, noExpClaims, jwtSecret)
	if _, err := ParseToken(noExpTok); err == nil {
		t.Fatalf("token tanpa klaim exp harus ditolak")
	}

	// 6. Expired ditolak
	expiredClaims := validClaims
	expiredClaims.ExpiresAt = jwt.NewNumericDate(now.Add(-5 * time.Minute))
	expiredClaims.IssuedAt = jwt.NewNumericDate(now.Add(-2 * time.Hour))
	expiredTok := signCustomJWT(t, jwt.SigningMethodHS256, expiredClaims, jwtSecret)
	if _, err := ParseToken(expiredTok); err == nil {
		t.Fatalf("token expired harus ditolak")
	}

	// 7. Signature invalid ditolak
	badSigTok := signCustomJWT(t, jwt.SigningMethodHS256, validClaims, []byte("wrong-secret-03c"))
	if _, err := ParseToken(badSigTok); err == nil {
		t.Fatalf("token signature invalid harus ditolak")
	}
}

func TestAuthenticateRequest_UserIDDeletionAndSSRStrictness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &stubUserRepo{
		users: map[string]models.User{
			"alice": {ID: 10, Username: "alice", FullName: "Alice", Role: models.RoleUser, TokenVersion: 1},
		},
	}

	store := cookie.NewStore([]byte("test-session-secret-32-bytes-minimum!"))
	r := gin.New()
	r.Use(sessions.Sessions("gin_books_session", store))
	r.GET("/api-check", AuthRequired(repo), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	r.GET("/ssr-check", func(c *gin.Context) {
		u, cleanup, status, err := AuthenticateRequest(c, repo, false)
		if err != nil || u == nil {
			c.JSON(status, gin.H{
				"clear_session": cleanup.ClearSession,
				"clear_cookie":  cleanup.ClearAuthCookie,
			})
			return
		}
		c.Status(http.StatusOK)
	})
	r.GET("/seed-session", func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("user_id", uint(999))
		s.Set("username", "alice")
		s.Set("token_version", 1)
		_ = s.Save()
		c.Status(http.StatusOK)
	})
	r.GET("/seed-valid-session", func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("user_id", uint(10))
		s.Set("username", "alice")
		s.Set("token_version", 1)
		_ = s.Save()
		c.Status(http.StatusOK)
	})
	r.GET("/seed-csrf-session", func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set(CSRFSessionKey, "csrf-only-token")
		_ = s.Save()
		c.Status(http.StatusOK)
	})

	now := time.Now()

	// Helper membuat request ke router uji
	call := func(path string, bearer string, ck *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if ck != nil {
			req.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	assertSSRCleanup := func(t *testing.T, w *httptest.ResponseRecorder, wantSession, wantCookie bool) {
		t.Helper()
		var body struct {
			ClearSession bool `json:"clear_session"`
			ClearCookie  bool `json:"clear_cookie"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("gagal decode body SSR cleanup: %v (%s)", err, w.Body.String())
		}
		if body.ClearSession != wantSession || body.ClearCookie != wantCookie {
			t.Fatalf("cleanup = %+v, want ClearSession=%v ClearCookie=%v", body, wantSession, wantCookie)
		}
	}

	// 0. Session UserID cocok (valid) diterima & pre-auth CSRF-only session tidak ditandai ClearSession
	wValidSeed := call("/seed-valid-session", "", nil)
	if w := call("/ssr-check", "", wValidSeed.Result().Cookies()[0]); w.Code != http.StatusOK {
		t.Fatalf("Session UserID cocok SSR status = %d, want 200", w.Code)
	}
	wCSRFSeed := call("/seed-csrf-session", "", nil)
	wCSRFCheck := call("/ssr-check", "", wCSRFSeed.Result().Cookies()[0])
	if wCSRFCheck.Code != http.StatusUnauthorized {
		t.Fatalf("CSRF-only session SSR status = %d, want 401", wCSRFCheck.Code)
	}
	assertSSRCleanup(t, wCSRFCheck, false, false)

	// 1. UserID mismatch pada JWT ditolak 401
	wrongIDTok := signCustomJWT(t, jwt.SigningMethodHS256, JWTClaims{
		UserID: 999, Username: "alice", Role: models.RoleUser, TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))},
	}, jwtSecret)
	if w := call("/api-check", wrongIDTok, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("JWT UserID mismatch status = %d, want 401", w.Code)
	}

	// 2. Session UserID mismatch ditolak 401 dan SSR menandai ClearSession=true
	wSeed := call("/seed-session", "", nil)
	sessionCookies := wSeed.Result().Cookies()
	if len(sessionCookies) == 0 {
		t.Fatalf("gagal membuat cookie session uji")
	}
	if w := call("/api-check", "", sessionCookies[0]); w.Code != http.StatusUnauthorized {
		t.Fatalf("Session UserID mismatch API status = %d, want 401", w.Code)
	}
	wSSRBadSession := call("/ssr-check", "", sessionCookies[0])
	if wSSRBadSession.Code != http.StatusUnauthorized {
		t.Fatalf("Session UserID mismatch SSR status = %d, want 401", wSSRBadSession.Code)
	}
	assertSSRCleanup(t, wSSRBadSession, true, false)

	// 3. HS512, RS256, dan token tanpa exp ditolak di jalur SSR (allowBearer=false) sekaligus ClearAuthCookie=true
	hs512Tok := signCustomJWT(t, jwt.SigningMethodHS512, JWTClaims{
		UserID: 10, Username: "alice", Role: models.RoleUser, TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))},
	}, jwtSecret)
	wHS512 := call("/ssr-check", "", &http.Cookie{Name: "auth_token", Value: hs512Tok})
	if wHS512.Code != http.StatusUnauthorized {
		t.Fatalf("SSR auth_token HS512 status = %d, want 401", wHS512.Code)
	}
	assertSSRCleanup(t, wHS512, false, true)

	noExpTok := signCustomJWT(t, jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": 10, "username": "alice", "role": models.RoleUser, "token_version": 1,
	}, jwtSecret)
	wNoExp := call("/ssr-check", "", &http.Cookie{Name: "auth_token", Value: noExpTok})
	if wNoExp.Code != http.StatusUnauthorized {
		t.Fatalf("SSR auth_token tanpa exp status = %d, want 401", wNoExp.Code)
	}
	assertSSRCleanup(t, wNoExp, false, true)

	rsaKey2, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gagal membuat kunci RSA uji: %v", err)
	}
	rs256Tok2 := signCustomJWT(t, jwt.SigningMethodRS256, JWTClaims{
		UserID: 10, Username: "alice", Role: models.RoleUser, TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))},
	}, rsaKey2)
	wRS256 := call("/ssr-check", "", &http.Cookie{Name: "auth_token", Value: rs256Tok2})
	if wRS256.Code != http.StatusUnauthorized {
		t.Fatalf("SSR auth_token RS256 status = %d, want 401", wRS256.Code)
	}
	assertSSRCleanup(t, wRS256, false, true)

	// 4. User dihapus lalu dibuat ulang dengan username sama namun ID baru -> token lama ditolak
	validTok, err := GenerateToken(repo.users["alice"])
	if err != nil {
		t.Fatalf("gagal membuat token alice: %v", err)
	}
	if w := call("/api-check", validTok, nil); w.Code != http.StatusOK {
		t.Fatalf("token alice awal = %d, want 200", w.Code)
	}
	repo.mu.Lock()
	delete(repo.users, "alice")
	repo.mu.Unlock()
	if w := call("/api-check", validTok, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("token setelah user dihapus = %d, want 401", w.Code)
	}
	// Re-create alice dengan ID berbeda (25) dan TokenVersion 1
	_ = repo.Create(&models.User{ID: 25, Username: "alice", FullName: "New Alice", Role: models.RoleUser, TokenVersion: 1})
	if w := call("/api-check", validTok, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("token akun lama dengan username sama ID berbeda = %d, want 401", w.Code)
	}

	// 5. extractPositiveUint menolak nilai non-positif dan tipe non-integer
	if _, ok := extractPositiveUint(0); ok {
		t.Fatalf("extractPositiveUint(0) harus false")
	}
	if _, ok := extractPositiveUint(-1); ok {
		t.Fatalf("extractPositiveUint(-1) harus false")
	}
	if _, ok := extractPositiveUint("10"); ok {
		t.Fatalf("extractPositiveUint(\"10\") harus false")
	}
}

func TestCalculateRetryAfterSeconds_Deterministic(t *testing.T) {
	cases := []struct {
		name string
		d    time.Duration
		want int
	}{
		{"fractional_59_9s", 59900 * time.Millisecond, 60},
		{"fractional_1_1s", 1100 * time.Millisecond, 2},
		{"subsecond_0_4s", 400 * time.Millisecond, 1},
		{"zero", 0, 1},
		{"negative", -5 * time.Second, 1},
		{"exact_10s", 10 * time.Second, 10},
		{"capped_max", 100000 * time.Hour, maxRetryAfterSeconds},
	}
	for _, tc := range cases {
		if got := CalculateRetryAfterSeconds(tc.d); got != tc.want {
			t.Fatalf("%s: CalculateRetryAfterSeconds(%v) = %d, want %d", tc.name, tc.d, got, tc.want)
		}
	}
}

func TestRateLimitStore_CapacityCleanupRecoveryAndInvalidConfig(t *testing.T) {
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	// 1. Konfigurasi invalid (maxRequests <= 0 atau window <= 0) bersifat fail-closed
	if ok, _ := newRateLimitStore(0, time.Minute, 10).allow("192.0.2.1", base); ok {
		t.Fatalf("maxRequests=0 harus fail-closed")
	}
	if ok, _ := newRateLimitStore(5, 0, 10).allow("192.0.2.1", base); ok {
		t.Fatalf("window=0 harus fail-closed")
	}

	// 2. ClientIP kosong atau tidak valid ditolak fail-closed
	s := newRateLimitStore(2, time.Minute, 2)
	if ok, _ := s.allow("", base); ok {
		t.Fatalf("empty ClientIP harus fail-closed")
	}
	if ok, _ := s.allow("not-an-ip", base); ok {
		t.Fatalf("invalid ClientIP harus fail-closed")
	}

	// 3. Request pertama, tepat pada limit (2), ke-3 ditolak, IP berbeda terpisah
	if ok, _ := s.allow("198.51.100.1", base); !ok {
		t.Fatalf("request #1 harus diterima")
	}
	if ok, _ := s.allow("198.51.100.1", base.Add(time.Second)); !ok {
		t.Fatalf("request #2 (tepat batas) harus diterima")
	}
	if ok, secs := s.allow("198.51.100.1", base.Add(2*time.Second)); ok || secs != 58 {
		t.Fatalf("request #3 harus ditolak dengan retryAfter=58, got (%v, %d)", ok, secs)
	}

	// IP berbeda (.2) mengisi slot ke-2 (maxBuckets=2)
	if ok, _ := s.allow("198.51.100.2", base.Add(10*time.Second)); !ok {
		t.Fatalf("IP berbeda .2 harus diterima")
	}

	// 4. Hard capacity exhaustion (maxBuckets=2): IP baru (.3) ditolak fail-closed TANPA menghapus/reset .1 atau .2
	if ok, secs := s.allow("198.51.100.3", base.Add(15*time.Second)); ok || secs < 1 {
		t.Fatalf("IP .3 saat kapasitas penuh harus fail-closed, got (%v, %d)", ok, secs)
	}
	if len(s.buckets) != 2 {
		t.Fatalf("map buckets = %d, tidak boleh melebihi maxBuckets=2", len(s.buckets))
	}
	if ok, _ := s.allow("198.51.100.1", base.Add(16*time.Second)); ok {
		t.Fatalf("bucket aktif .1 tidak boleh ter-reset saat kapasitas penuh")
	}

	// 5. Cleanup hanya menghapus bucket expired (.1 expired di +61s) dan mempertahankan bucket aktif (.2 belum expired hingga +70s)
	// Pada +65s, .1 sudah expired (resetAt=+60s), sedangkan .2 masih aktif (resetAt=+70s).
	// Panggil .3 pada +65s memicu sweepExpiredLocked: .1 dihapus, .2 dipertahankan, .3 diterima!
	if ok, _ := s.allow("198.51.100.3", base.Add(65*time.Second)); !ok {
		t.Fatalf("IP .3 setelah .1 expired harus diterima melalui cleanup")
	}
	if _, exists1 := s.buckets["198.51.100.1"]; exists1 {
		t.Fatalf("bucket expired .1 seharusnya dihapus cleanup")
	}
	if b2, exists2 := s.buckets["198.51.100.2"]; !exists2 || b2.count != 1 {
		t.Fatalf("bucket aktif .2 harus dipertahankan cleanup, got exists=%v b=%+v", exists2, b2)
	}

	// 6. Pemulihan setelah window (.2 di +71s mendapat window baru)
	if ok, _ := s.allow("198.51.100.2", base.Add(71*time.Second)); !ok {
		t.Fatalf("IP .2 setelah window berakhir harus pulih dan diterima")
	}
}

func TestCORSMiddleware_StrictAllowlistVaryAndPreflight(t *testing.T) {
	gin.SetMode(gin.TestMode)

	newCORS := func(mode, allowed string, preVary bool) *gin.Engine {
		t.Setenv("GIN_MODE", mode)
		t.Setenv("ALLOWED_ORIGINS", allowed)
		r := gin.New()
		if preVary {
			r.Use(func(c *gin.Context) {
				c.Writer.Header().Add("Vary", "Accept-Encoding")
				c.Next()
			})
		}
		r.Use(CORSMiddleware())
		r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
		return r
	}

	// 1. Development & Release dengan ALLOWED_ORIGINS kosong -> TIDAK pernah memakai wildcard '*'
	for _, mode := range []string{"debug", "release"} {
		rEmpty := newCORS(mode, "", false)
		req := httptest.NewRequest("GET", "/ping", nil)
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		rEmpty.ServeHTTP(w, req)
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("%s empty ALLOWED_ORIGINS tidak boleh mengirim ACAO, got %q", mode, w.Header().Get("Access-Control-Allow-Origin"))
		}
	}

	// 2. Wildcard '*' atau invalid entry -> akses lintas-origin dinonaktifkan (tidak memantulkan Origin)
	for _, bad := range []string{"*", "https://bad.example/path"} {
		rBad := newCORS("release", bad, false)
		req := httptest.NewRequest("GET", "/ping", nil)
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		rBad.ServeHTTP(w, req)
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("ALLOWED_ORIGINS=%q tidak boleh mengirim ACAO, got %q", bad, w.Header().Get("Access-Control-Allow-Origin"))
		}
	}

	// 3. Exact match, scheme/port mismatch, foreign, empty origin, Vary: Origin & pre-existing Vary
	r := newCORS("release", "http://localhost:3000, https://app.example.com", true)

	// Allowed exact
	reqOK := httptest.NewRequest("GET", "/ping", nil)
	reqOK.Header.Set("Origin", "http://localhost:3000")
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK || wOK.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("allowed origin gagal: code=%d ACAO=%q", wOK.Code, wOK.Header().Get("Access-Control-Allow-Origin"))
	}
	if varyJoined := strings.Join(wOK.Header().Values("Vary"), ", "); !strings.Contains(varyJoined, "Accept-Encoding") || !strings.Contains(varyJoined, "Origin") {
		t.Fatalf("Vary harus mempertahankan Accept-Encoding dan menambah Origin, got %v", wOK.Header().Values("Vary"))
	}

	// Foreign, different scheme, different port, empty origin -> no ACAO, tetap memiliki Vary: Origin
	for _, org := range []string{"https://evil.example", "https://localhost:3000", "http://localhost:3001", "http://localhost:3000.evil.example", ""} {
		req := httptest.NewRequest("GET", "/ping", nil)
		if org != "" {
			req.Header.Set("Origin", org)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("Origin %q seharusnya tidak mendapat ACAO, got %q", org, w.Header().Get("Access-Control-Allow-Origin"))
		}
		if !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Origin") {
			t.Fatalf("Origin %q saat allowlist aktif wajib tetap mengirim Vary: Origin", org)
		}
	}

	// 4. Preflight OPTIONS: valid, foreign origin, method ditolak, header ditolak
	reqPreOK := httptest.NewRequest("OPTIONS", "/ping", nil)
	reqPreOK.Header.Set("Origin", "https://app.example.com")
	reqPreOK.Header.Set("Access-Control-Request-Method", "POST")
	reqPreOK.Header.Set("Access-Control-Request-Headers", "Content-Type, X-CSRF-Token")
	wPreOK := httptest.NewRecorder()
	r.ServeHTTP(wPreOK, reqPreOK)
	if wPreOK.Code != http.StatusNoContent || wPreOK.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" || wPreOK.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Fatalf("valid preflight gagal: code=%d headers=%+v", wPreOK.Code, wPreOK.Header())
	}

	for name, hdrs := range map[string]map[string]string{
		"foreign_origin":     {"Origin": "https://evil.example", "Access-Control-Request-Method": "POST"},
		"disallowed_method":  {"Origin": "https://app.example.com", "Access-Control-Request-Method": "TRACE"},
		"disallowed_header":  {"Origin": "https://app.example.com", "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "X-Evil-Header"},
	} {
		reqPreBad := httptest.NewRequest("OPTIONS", "/ping", nil)
		for k, v := range hdrs {
			reqPreBad.Header.Set(k, v)
		}
		wPreBad := httptest.NewRecorder()
		r.ServeHTTP(wPreBad, reqPreBad)
		if wPreBad.Code != http.StatusForbidden {
			t.Fatalf("%s preflight status = %d, want 403", name, wPreBad.Code)
		}
		if wPreBad.Header().Get("Access-Control-Allow-Origin") != "" || wPreBad.Header().Get("Access-Control-Allow-Methods") != "" || wPreBad.Header().Get("Access-Control-Allow-Headers") != "" {
			t.Fatalf("%s preflight ditolak tidak boleh mengirim header CORS permissive: %+v", name, wPreBad.Header())
		}
	}
}

func assertStrictSecurityHeaders(t *testing.T, hdr http.Header, wantHSTS bool) {
	t.Helper()
	if got := hdr.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := hdr.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := hdr.Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Fatalf("Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}
	const wantPerm = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), bluetooth=(), accelerometer=(), gyroscope=(), magnetometer=(), fullscreen=()"
	if got := hdr.Get("Permissions-Policy"); got != wantPerm {
		t.Fatalf("Permissions-Policy = %q, want %q", got, wantPerm)
	}
	csp := hdr.Get("Content-Security-Policy")
	for _, wantPart := range []string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' https://fonts.googleapis.com",
		"style-src-attr 'none'",
		"font-src 'self' https://fonts.gstatic.com",
		"img-src 'self' data: blob:",
		"frame-src 'self' blob:",
		"connect-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	} {
		if !strings.Contains(csp, wantPart) {
			t.Fatalf("CSP kehilangan directive %q: %q", wantPart, csp)
		}
	}
	for _, forbidden := range []string{"'unsafe-inline'", "'unsafe-eval'"} {
		if strings.Contains(csp, forbidden) {
			t.Fatalf("CSP tidak boleh mengandung %s: %q", forbidden, csp)
		}
	}
	hsts := hdr.Get("Strict-Transport-Security")
	if wantHSTS {
		if hsts != "max-age=31536000" {
			t.Fatalf("Strict-Transport-Security = %q, want max-age=31536000", hsts)
		}
		if strings.Contains(strings.ToLower(hsts), "includesubdomains") || strings.Contains(strings.ToLower(hsts), "preload") {
			t.Fatalf("HSTS tidak boleh menyertakan includeSubDomains atau preload tanpa verifikasi subdomain: %q", hsts)
		}
	} else if hsts != "" {
		t.Fatalf("Strict-Transport-Security tidak boleh dikirim pada HTTP non-HTTPS: %q", hsts)
	}
}

func TestRequestInfo_SecurityHeadersHSTSAndTrustedProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestInfo())
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/redirect", func(c *gin.Context) { c.Redirect(http.StatusFound, "/login") })
	r.GET("/err400", func(c *gin.Context) { c.JSON(http.StatusBadRequest, gin.H{"error": "bad"}) })

	cases := []struct {
		name           string
		trustedProxies string
		path           string
		remoteAddr     string
		xfp            string
		directTLS      bool
		wantStatus     int
		wantHSTS       bool
	}{
		{name: "plain_http", trustedProxies: "", path: "/ping", remoteAddr: "203.0.113.10:1234", wantStatus: http.StatusOK, wantHSTS: false},
		{name: "direct_tls", trustedProxies: "", path: "/ping", remoteAddr: "203.0.113.10:1234", directTLS: true, wantStatus: http.StatusOK, wantHSTS: true},
		{name: "trusted_proxy_https", trustedProxies: "10.0.0.0/8", path: "/ping", remoteAddr: "10.1.2.3:443", xfp: "https", wantStatus: http.StatusOK, wantHSTS: true},
		{name: "trusted_proxy_https_redirect", trustedProxies: "127.0.0.1/32", path: "/redirect", remoteAddr: "127.0.0.1:8080", xfp: "HTTPS", wantStatus: http.StatusFound, wantHSTS: true},
		{name: "trusted_proxy_https_error", trustedProxies: "127.0.0.1/32", path: "/err400", remoteAddr: "127.0.0.1:8080", xfp: "https", wantStatus: http.StatusBadRequest, wantHSTS: true},
		{name: "trusted_proxy_http", trustedProxies: "127.0.0.1/32", path: "/ping", remoteAddr: "127.0.0.1:8080", xfp: "http", wantStatus: http.StatusOK, wantHSTS: false},
		{name: "untrusted_proxy_spoof_https", trustedProxies: "10.0.0.1/32", path: "/ping", remoteAddr: "198.51.100.99:5555", xfp: "https", wantStatus: http.StatusOK, wantHSTS: false},
		{name: "empty_trusted_proxies_spoof_https", trustedProxies: "", path: "/ping", remoteAddr: "127.0.0.1:5555", xfp: "https", wantStatus: http.StatusOK, wantHSTS: false},
		{name: "invalid_trusted_proxies_spoof_https", trustedProxies: "not-a-cidr", path: "/ping", remoteAddr: "127.0.0.1:5555", xfp: "https", wantStatus: http.StatusOK, wantHSTS: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TRUSTED_PROXIES", tc.trustedProxies)
			req := httptest.NewRequest("GET", tc.path, nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xfp != "" {
				req.Header.Set("X-Forwarded-Proto", tc.xfp)
			}
			if tc.directTLS {
				req.TLS = &tls.ConnectionState{HandshakeComplete: true}
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			assertStrictSecurityHeaders(t, w.Header(), tc.wantHSTS)
		})
	}
}
