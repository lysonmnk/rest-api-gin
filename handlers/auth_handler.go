package handlers

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/lysonmnk/rest-api-gin/config"
	"github.com/lysonmnk/rest-api-gin/middleware"
	"github.com/lysonmnk/rest-api-gin/models"
	"github.com/lysonmnk/rest-api-gin/repository"
	"gorm.io/gorm"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)

const maxAvatarDataLen = 512 * 1024

type AuthHandler struct {
	userRepo repository.UserRepository
}

// NewAuthHandler membuat instance baru AuthHandler.
func NewAuthHandler(userRepo repository.UserRepository) *AuthHandler {
	return &AuthHandler{userRepo: userRepo}
}

func isCookieSecure(c *gin.Context) bool {
	if secure, err := config.ResolveCookieSecure(); err == nil && secure {
		return true
	}
	if c.Request.TLS != nil {
		return true
	}
	return middleware.IsTrustedProxyRequest(c.Request) && strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
}

// Login memproses autentikasi username/password dan menerbitkan session + JWT bertanda tangan.
func (h *AuthHandler) Login(c *gin.Context) {
	var input models.LoginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Username dan password wajib diisi",
		})
		return
	}

	input.Username = strings.TrimSpace(input.Username)
	if input.Username == "" || input.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Username dan password tidak boleh kosong",
		})
		return
	}

	user, err := h.userRepo.FindByUsername(input.Username)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status":  "error",
			"message": "Username atau password salah",
		})
		return
	}

	if !middleware.CheckPasswordHash(input.Password, user.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status":  "error",
			"message": "Username atau password salah",
		})
		return
	}

	token, err := middleware.GenerateToken(*user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal membuat token autentikasi",
		})
		return
	}

	rotatedCSRF, err := middleware.GenerateCSRFToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menyiapkan token keamanan sesi",
		})
		return
	}

	session := sessions.Default(c)
	session.Clear()
	session.Set("user_id", user.ID)
	session.Set("username", user.Username)
	session.Set("full_name", user.FullName)
	session.Set("role", user.Role)
	session.Set("token_version", middleware.EffectiveTokenVersion(user.TokenVersion))
	session.Set(middleware.CSRFSessionKey, rotatedCSRF)
	if err := session.Save(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menyimpan session login",
		})
		return
	}

	secure := isCookieSecure(c)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("auth_token", token, 3600*24, "/", "", secure, true)

	c.JSON(http.StatusOK, gin.H{
		"status":     "success",
		"message":    "Login berhasil",
		"token":      token,
		"csrf_token": rotatedCSRF,
		"data": gin.H{
			"id":          user.ID,
			"username":    user.Username,
			"full_name":   user.FullName,
			"role":        user.Role,
			"card_handle": user.CardHandle,
			"card_role":   user.CardRole,
			"card_org":    user.CardOrg,
			"card_motto":  user.CardMotto,
			"avatar_data": user.AvatarData,
		},
	})
}

func (h *AuthHandler) revokeCurrentUserToken(c *gin.Context) {
	username := c.GetString("username")
	var expectedUserID uint
	if uid, exists := c.Get("userID"); exists {
		if id, ok := uid.(uint); ok {
			expectedUserID = id
		}
	}
	if username == "" {
		session := sessions.Default(c)
		if uname, ok := session.Get("username").(string); ok && uname != "" {
			username = uname
		}
	}
	if username == "" {
		tokenStr := ""
		if cookie, err := c.Cookie("auth_token"); err == nil && cookie != "" {
			tokenStr = cookie
		}
		if tokenStr == "" {
			if authHeader := c.GetHeader("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
				tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			}
		}
		if tokenStr != "" {
			if claims, err := middleware.ParseToken(tokenStr); err == nil {
				username = claims.Username
				expectedUserID = claims.UserID
			}
		}
	}
	if username == "" {
		return
	}
	if user, err := h.userRepo.FindByUsername(username); err == nil && user != nil {
		if expectedUserID != 0 && user.ID != expectedUserID {
			return
		}
		user.TokenVersion = middleware.EffectiveTokenVersion(user.TokenVersion) + 1
		if err := h.userRepo.Update(user); err != nil {
			log.Printf("Peringatan: gagal menaikkan token_version saat logout %s: %v", username, err)
		}
	}
}

func clearAuthCookies(c *gin.Context, cleanup middleware.AuthCleanup) {
	if !cleanup.ClearSession && !cleanup.ClearAuthCookie {
		return
	}
	secure := isCookieSecure(c)
	if cleanup.ClearSession {
		session := sessions.Default(c)
		session.Clear()
		session.Options(sessions.Options{
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
		})
		if err := session.Save(); err != nil {
			log.Printf("Peringatan: gagal menghapus session saat pembersihan: %v", err)
		}
	}
	if cleanup.ClearAuthCookie {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("auth_token", "", -1, "/", "", secure, true)
	}
}

func clearAuthSession(c *gin.Context) {
	clearAuthCookies(c, middleware.AuthCleanup{
		ClearSession:    true,
		ClearAuthCookie: true,
	})
}

// Register mendaftarkan akun pengguna baru dengan role default User.
func (h *AuthHandler) Register(c *gin.Context) {
	var input models.RegisterInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Username dan password wajib diisi",
		})
		return
	}

	input.Username = strings.TrimSpace(input.Username)
	input.FullName = strings.TrimSpace(input.FullName)
	if !usernamePattern.MatchString(input.Username) {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Username harus 3–32 karakter (huruf, angka, titik, garis bawah, atau tanda hubung)",
		})
		return
	}
	if utf8.RuneCountInString(input.Password) < 6 || len(input.Password) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Password minimal 6 karakter dan maksimal 72 byte",
		})
		return
	}
	if len(input.FullName) > 80 {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Nama lengkap maksimal 80 karakter",
		})
		return
	}
	if input.FullName == "" {
		input.FullName = input.Username
	}

	_, err := h.userRepo.FindByUsername(input.Username)
	if err == nil {
		c.JSON(http.StatusConflict, gin.H{
			"status":  "error",
			"message": "Username sudah digunakan",
		})
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal memeriksa ketersediaan username",
		})
		return
	}

	hashed, err := middleware.HashPassword(input.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal memproses password",
		})
		return
	}

	user := models.User{
		Username:     input.Username,
		Password:     hashed,
		FullName:     input.FullName,
		Role:         models.RoleUser,
		TokenVersion: 1,
	}
	if err := h.userRepo.Create(&user); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			c.JSON(http.StatusConflict, gin.H{
				"status":  "error",
				"message": "Username sudah digunakan",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menyimpan akun baru",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"status":  "success",
		"message": "Registrasi berhasil",
		"data": gin.H{
			"id":        user.ID,
			"username":  user.Username,
			"full_name": user.FullName,
			"role":      user.Role,
		},
	})
}

// Logout mencabut token aktif serta menghapus sesi login dan cookie autentikasi.
func (h *AuthHandler) Logout(c *gin.Context) {
	h.revokeCurrentUserToken(c)
	clearAuthSession(c)

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": "Logout berhasil",
	})
}

// Me mengembalikan informasi pengguna serta profil kartu lanyard yang sedang login saat ini.
func (h *AuthHandler) Me(c *gin.Context) {
	username := c.GetString("username")
	if user, err := h.userRepo.FindByUsername(username); err == nil && user != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": "success",
			"data": gin.H{
				"id":          user.ID,
				"username":    user.Username,
				"full_name":   user.FullName,
				"role":        user.Role,
				"card_handle": user.CardHandle,
				"card_role":   user.CardRole,
				"card_org":    user.CardOrg,
				"card_motto":  user.CardMotto,
				"avatar_data": user.AvatarData,
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data": gin.H{
			"id":        c.MustGet("userID"),
			"username":  username,
			"full_name": c.MustGet("fullName"),
			"role":      c.MustGet("role"),
		},
	})
}

func isValidAvatarData(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > maxAvatarDataLen {
		return false
	}
	return strings.HasPrefix(s, "data:image/png;base64,") ||
		strings.HasPrefix(s, "data:image/jpeg;base64,") ||
		strings.HasPrefix(s, "data:image/webp;base64,")
}

// UpdateProfile menyimpan perubahan profil tampilan kartu Lanyard ke database.
func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	var input models.ProfileUpdateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Data profil tidak valid",
		})
		return
	}

	fullName := strings.TrimSpace(input.FullName)
	cardHandle := strings.TrimLeft(strings.TrimSpace(input.CardHandle), "@")
	cardRole := strings.TrimSpace(input.CardRole)
	cardOrg := strings.TrimSpace(input.CardOrg)
	cardMotto := strings.TrimSpace(input.CardMotto)
	avatarData := strings.TrimSpace(input.AvatarData)

	if len(fullName) > 80 || len(cardHandle) > 32 || len(cardRole) > 40 || len(cardOrg) > 60 || len(cardMotto) > 120 {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Panjang field profil melebihi batas maksimal",
		})
		return
	}
	if !isValidAvatarData(avatarData) {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Format atau ukuran foto kartu tidak valid (maks 512 KB PNG/JPEG/WebP)",
		})
		return
	}

	user, err := h.userRepo.FindByUsername(c.GetString("username"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"status":  "error",
			"message": "Pengguna tidak ditemukan",
		})
		return
	}

	if fullName != "" {
		user.FullName = fullName
	}
	user.CardHandle = cardHandle
	user.CardRole = cardRole
	user.CardOrg = cardOrg
	user.CardMotto = cardMotto
	user.AvatarData = avatarData

	if err := h.userRepo.Update(user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": "Gagal menyimpan profil kartu",
		})
		return
	}

	session := sessions.Default(c)
	if session.Get("user_id") != nil {
		session.Set("full_name", user.FullName)
		if err := session.Save(); err != nil {
			log.Printf("Peringatan: gagal memperbarui session profil %s: %v", user.Username, err)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data": gin.H{
			"id":          user.ID,
			"username":    user.Username,
			"full_name":   user.FullName,
			"role":        user.Role,
			"card_handle": user.CardHandle,
			"card_role":   user.CardRole,
			"card_org":    user.CardOrg,
			"card_motto":  user.CardMotto,
			"avatar_data": user.AvatarData,
		},
	})
}

// ShowLoginPage merender halaman form login setelah memvalidasi sesi/cookie terhadap database.
func (h *AuthHandler) ShowLoginPage(c *gin.Context) {
	user, cleanup, _, err := middleware.AuthenticateRequest(c, h.userRepo, false)
	clearAuthCookies(c, cleanup)
	if err == nil && user != nil {
		c.Redirect(http.StatusFound, "/")
		return
	}
	c.File("templates/login.html")
}
