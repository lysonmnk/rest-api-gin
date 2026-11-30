package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const (
	CSRFSessionKey = "csrf_token"
	CSRFHeaderName = "X-CSRF-Token"
	csrfEntropyLen = 32
)

// GenerateCSRFToken membuat token CSRF acak minimal 32 byte dengan encoding Base64 URL-safe.
func GenerateCSRFToken() (string, error) {
	buf := make([]byte, csrfEntropyLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func parseTrustedProxyNets() []*net.IPNet {
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if raw == "" {
		return nil
	}
	var nets []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "/") {
			if _, ipNet, err := net.ParseCIDR(trimmed); err == nil {
				nets = append(nets, ipNet)
			}
			continue
		}
		if ip := net.ParseIP(trimmed); ip != nil {
			maskBits := 32
			if ip.To4() == nil {
				maskBits = 128
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(maskBits, maskBits)})
		}
	}
	return nets
}

// IsTrustedProxyRequest memeriksa apakah koneksi TCP langsung berasal dari daftar TRUSTED_PROXIES.
func IsTrustedProxyRequest(r *http.Request) bool {
	return isFromTrustedProxy(r, parseTrustedProxyNets())
}

func isFromTrustedProxy(r *http.Request, trustedNets []*net.IPNet) bool {
	if r == nil || len(trustedNets) == 0 {
		return false
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	for _, n := range trustedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func parseExplicitAllowedOrigins() []string {
	raw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	if raw == "" {
		return nil
	}
	var origins []string
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" || trimmed == "*" {
			continue
		}
		if norm, ok := normalizeOrigin(trimmed); ok {
			origins = append(origins, norm)
		}
	}
	return origins
}

func normalizeOrigin(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host), true
}

func effectiveServerOrigin(r *http.Request, trustedNets []*net.IPNet) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if isFromTrustedProxy(r, trustedNets) {
		if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); strings.EqualFold(proto, "https") || strings.EqualFold(proto, "http") {
			scheme = strings.ToLower(proto)
		}
		if fwdHost := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); fwdHost != "" {
			host = fwdHost
		}
	}
	return strings.ToLower(scheme + "://" + host)
}

func isOriginTrusted(rawOrigin, serverOrigin string, allowedOrigins []string) bool {
	norm, ok := normalizeOrigin(rawOrigin)
	if !ok {
		return false
	}
	if serverOrigin != "" && norm == serverOrigin {
		return true
	}
	for _, allowed := range allowedOrigins {
		if norm == allowed {
			return true
		}
	}
	return false
}

func validateBrowserOriginAndMetadata(c *gin.Context, trustedNets []*net.IPNet, allowedOrigins []string) bool {
	serverOrigin := effectiveServerOrigin(c.Request, trustedNets)
	secFetchSite := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")))
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	referer := strings.TrimSpace(c.GetHeader("Referer"))

	switch secFetchSite {
	case "cross-site":
		return false
	case "same-site":
		// Subdomain pada eTLD+1 yang sama tidak otomatis dianggap aman; wajib cocok exact Origin / ALLOWED_ORIGINS.
		if origin == "" || !isOriginTrusted(origin, serverOrigin, allowedOrigins) {
			return false
		}
	}

	if origin != "" {
		return isOriginTrusted(origin, serverOrigin, allowedOrigins)
	}
	if referer != "" {
		return isOriginTrusted(referer, serverOrigin, allowedOrigins)
	}
	return true
}

func hasCookieTransport(c *gin.Context) bool {
	if v, err := c.Cookie("auth_token"); err == nil && strings.TrimSpace(v) != "" {
		return true
	}
	if v, err := c.Cookie("gin_books_session"); err == nil && strings.TrimSpace(v) != "" {
		return true
	}
	return false
}

// GetCSRFTokenHandler menerbitkan atau mengembalikan CSRF token terikat session tanpa cache.
func GetCSRFTokenHandler() gin.HandlerFunc {
	trustedNets := parseTrustedProxyNets()
	allowedOrigins := parseExplicitAllowedOrigins()

	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")

		if !validateBrowserOriginAndMetadata(c, trustedNets, allowedOrigins) {
			c.JSON(http.StatusForbidden, gin.H{
				"status":  "error",
				"message": "Akses ditolak: origin permintaan tidak tepercaya",
			})
			c.Abort()
			return
		}

		session := sessions.Default(c)
		token, _ := session.Get(CSRFSessionKey).(string)
		if strings.TrimSpace(token) == "" {
			generated, err := GenerateCSRFToken()
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"status":  "error",
					"message": "Gagal menyiapkan token keamanan sesi",
				})
				c.Abort()
				return
			}
			token = generated
			session.Set(CSRFSessionKey, token)
			if err := session.Save(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"status":  "error",
					"message": "Gagal menyimpan token keamanan sesi",
				})
				c.Abort()
				return
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"status":     "success",
			"csrf_token": token,
			"data": gin.H{
				"csrf_token": token,
			},
		})
	}
}

// CSRFProtection memvalidasi Origin/Fetch Metadata serta Synchronizer Token X-CSRF-Token untuk mutasi berbasis cookie & pre-auth.
func CSRFProtection() gin.HandlerFunc {
	trustedNets := parseTrustedProxyNets()
	allowedOrigins := parseExplicitAllowedOrigins()

	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}

		reqPath := c.Request.URL.Path
		isPreAuth := reqPath == "/api/login" || reqPath == "/api/register"
		hasCookie := hasCookieTransport(c)
		hasBearer := strings.HasPrefix(c.GetHeader("Authorization"), "Bearer ")

		// Klien API non-browser murni dengan Authorization: Bearer tanpa cookie autentikasi dikecualikan dari CSRF token,
		// tetapi tetap ditolak jika membawa header browser cross-site/origin asing.
		if !isPreAuth && !hasCookie && hasBearer {
			if !validateBrowserOriginAndMetadata(c, trustedNets, allowedOrigins) {
				c.JSON(http.StatusForbidden, gin.H{
					"status":  "error",
					"message": "Akses ditolak: origin permintaan tidak tepercaya",
				})
				c.Abort()
				return
			}
			c.Next()
			return
		}

		if !validateBrowserOriginAndMetadata(c, trustedNets, allowedOrigins) {
			c.JSON(http.StatusForbidden, gin.H{
				"status":  "error",
				"message": "Akses ditolak: validasi origin atau fetch metadata gagal",
			})
			c.Abort()
			return
		}

		session := sessions.Default(c)
		expected, _ := session.Get(CSRFSessionKey).(string)
		provided := strings.TrimSpace(c.GetHeader(CSRFHeaderName))

		if expected == "" || provided == "" ||
			len(expected) != len(provided) ||
			subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
			c.JSON(http.StatusForbidden, gin.H{
				"status":  "error",
				"message": "Token CSRF tidak valid atau tidak ditemukan",
			})
			c.Abort()
			return
		}

		c.Next()
	}
}
