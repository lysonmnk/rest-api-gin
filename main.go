package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/lysonmnk/rest-api-gin/config"
	"github.com/lysonmnk/rest-api-gin/handlers"
	"github.com/lysonmnk/rest-api-gin/middleware"
	"github.com/lysonmnk/rest-api-gin/migrations"
	"github.com/lysonmnk/rest-api-gin/repository"
	"github.com/lysonmnk/rest-api-gin/services"
	"gorm.io/gorm"
)

var sessionSecret = config.GetSecret("SESSION_SECRET")

// These variables can be set at build time with Go linker flags (-X main.version=...).
var version = "dev"
var gitCommit = "unknown"
var buildTime = "unknown"

type releaseMetadata struct {
	Version   string `json:"version"`
	GitCommit string `json:"gitCommit"`
	BuildTime string `json:"buildTime"`
}

func metadataOrDefault(raw, fallback string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed
	}
	return fallback
}

func getReleaseMetadata() releaseMetadata {
	return releaseMetadata{
		Version:   metadataOrDefault(version, "dev"),
		GitCommit: metadataOrDefault(gitCommit, "unknown"),
		BuildTime: metadataOrDefault(buildTime, "unknown"),
	}
}

func logReleaseMetadata() {
	metadata := getReleaseMetadata()
	log.Printf("Release metadata: version=%s git_commit=%s build_time=%s", metadata.Version, metadata.GitCommit, metadata.BuildTime)
}

// RouterDeps menampung seluruh dependency terpusat untuk konfigurasi router Gin.
type RouterDeps struct {
	UserRepo         repository.UserRepository
	BookRepo         repository.BookRepository
	LoanRepo         repository.LoanRepository
	DB               *gorm.DB
	PDFDir           string
	DisableRateLimit bool
}

// setupRouter mengonfigurasi routing dan middleware aplikasi dengan database GORM.
func setupRouter(db *gorm.DB) *gin.Engine {
	return SetupRouter(RouterDeps{
		UserRepo: repository.NewUserRepository(db),
		BookRepo: repository.NewBookRepository(db),
		LoanRepo: repository.NewLoanRepository(db),
		DB:       db,
		PDFDir:   config.GetEnv("UPLOAD_DIR", services.DefaultPDFDir),
	})
}

// setupRouterWithRepos memfasilitasi unit test router tanpa DB nyata.
func setupRouterWithRepos(userRepo repository.UserRepository, bookRepo repository.BookRepository) *gin.Engine {
	return SetupRouter(RouterDeps{
		UserRepo:         userRepo,
		BookRepo:         bookRepo,
		PDFDir:           services.DefaultPDFDir,
		DisableRateLimit: true,
	})
}

// setupRouterWithReposAndPDFDir memfasilitasi unit test PDF dengan direktori terisolasi.
func setupRouterWithReposAndPDFDir(userRepo repository.UserRepository, bookRepo repository.BookRepository, pdfDir string) *gin.Engine {
	return SetupRouter(RouterDeps{
		UserRepo:         userRepo,
		BookRepo:         bookRepo,
		PDFDir:           pdfDir,
		DisableRateLimit: true,
	})
}

// setupRouterWithAllRepos memfasilitasi unit test lengkap termasuk repository Loan.
func setupRouterWithAllRepos(userRepo repository.UserRepository, bookRepo repository.BookRepository, loanRepo repository.LoanRepository, pdfDir string) *gin.Engine {
	return SetupRouter(RouterDeps{
		UserRepo:         userRepo,
		BookRepo:         bookRepo,
		LoanRepo:         loanRepo,
		PDFDir:           pdfDir,
		DisableRateLimit: true,
	})
}

// SetupRouter mengonfigurasi routing, keamanan, dan seluruh handler aplikasi.
func SetupRouter(deps RouterDeps) *gin.Engine {
	r := gin.New()
	proxies, proxyErr := config.LoadTrustedProxies()
	if proxyErr != nil {
		log.Printf("Peringatan konfigurasi TRUSTED_PROXIES tidak valid (%v); menonaktifkan kepercayaan proxy (RemoteAddr saja)", proxyErr)
		proxies = nil
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		log.Printf("Peringatan konfigurasi trusted proxies: %v; fallback ke SetTrustedProxies(nil)", err)
		_ = r.SetTrustedProxies(nil)
	}
	r.Use(gin.Logger())
	r.Use(gin.Recovery())
	r.Use(middleware.RequestInfo())
	r.Use(middleware.CORSMiddleware())

	cookieSecure, err := config.ResolveCookieSecure()
	if err != nil {
		log.Fatalf("Konfigurasi COOKIE_SECURE tidak valid: %v", err)
	}

	// Session Store (gin-contrib/sessions dengan cookie store aman)
	store := cookie.NewStore(sessionSecret)
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   3600 * 24,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   cookieSecure,
	})
	r.Use(sessions.Sessions("gin_books_session", store))

	bookSvc := services.NewBookService(deps.BookRepo, deps.LoanRepo, deps.PDFDir)
	loanSvc := services.NewLoanService(deps.LoanRepo)

	authHandler := handlers.NewAuthHandler(deps.UserRepo)
	bookHandler := handlers.NewBookHandler(bookSvc, deps.UserRepo)
	loanHandler := handlers.NewLoanHandler(loanSvc)

	// Health & Readiness Check
	r.GET("/version", func(c *gin.Context) {
		c.JSON(http.StatusOK, getReleaseMetadata())
	})
	r.GET("/health", func(c *gin.Context) {
		if deps.DB != nil {
			sqlDB, err := deps.DB.DB()
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy", "database": "error"})
				return
			}
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := sqlDB.PingContext(ctx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy", "database": "unreachable"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "database": "connected"})
	})

	// Aset statis logo, favicon, vendor, CSS & JS modular
	r.Static("/static", "./static")
	r.StaticFile("/favicon.ico", "./static/favicon.ico")

	// Halaman UI Web
	r.GET("/login", authHandler.ShowLoginPage)
	r.GET("/", bookHandler.ShowBooksPage)
	r.GET("/books", bookHandler.ShowBooksPage)

	csrfMiddleware := middleware.CSRFProtection()
	limit := func(maxReq int, win time.Duration) gin.HandlerFunc {
		if deps.DisableRateLimit {
			return func(c *gin.Context) { c.Next() }
		}
		return middleware.RateLimitMiddleware(maxReq, win)
	}
	authLimiter := limit(20, time.Minute)
	csrfLimiter := limit(60, time.Minute)
	exportLimiter := limit(15, time.Minute)
	pdfUploadLimiter := limit(10, time.Minute)
	pdfReadLimiter := limit(60, time.Minute)

	// Endpoint CSRF token pre-auth & post-auth (terikat session, no-store + proteksi rate-limit)
	r.GET("/api/csrf", csrfLimiter, middleware.GetCSRFTokenHandler())

	// Endpoint API Autentikasi Publik (+ proteksi rate-limit brute-force & CSRF pre-auth)
	r.POST("/api/register", authLimiter, csrfMiddleware, authHandler.Register)
	r.POST("/api/login", authLimiter, csrfMiddleware, authHandler.Login)

	// Endpoint API yang DILINDUNGI (Wajib Login, Session/JWT valid & CSRF untuk mutasi berbasis cookie)
	api := r.Group("/api")
	api.Use(middleware.AuthRequired(deps.UserRepo))
	api.Use(csrfMiddleware)
	{
		api.POST("/logout", authHandler.Logout)
		api.GET("/me", authHandler.Me)
		api.PUT("/me/profile", authHandler.UpdateProfile)
		api.GET("/books", bookHandler.GetBooks)
		api.GET("/books/stats", bookHandler.GetStats)
		api.GET("/books/export", exportLimiter, bookHandler.ExportBooksCSV)
		api.GET("/books/:id", bookHandler.GetBookByID)
		api.GET("/books/:id/pdf", pdfReadLimiter, bookHandler.GetBookPDF)
		api.PATCH("/books/:id/bookmark", bookHandler.ToggleBookmark)
		api.GET("/loans", loanHandler.GetLoans)
		api.POST("/loans", loanHandler.BorrowBook)
		api.PATCH("/loans/:id/return", loanHandler.ReturnBook)

		// Rute mutasi katalog khusus Admin/Administrator (RBAC)
		admin := api.Group("")
		admin.Use(middleware.AdminRequired())
		{
			admin.POST("/books", bookHandler.CreateBook)
			admin.PUT("/books/:id", bookHandler.UpdateBook)
			admin.PATCH("/books/:id/stock", bookHandler.AdjustStock)
			admin.POST("/books/:id/pdf", pdfUploadLimiter, bookHandler.UploadBookPDF)
			admin.DELETE("/books/:id/pdf", bookHandler.DeleteBookPDF)
			admin.DELETE("/books/:id", bookHandler.DeleteBook)
		}
	}

	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{
			"status":  "error",
			"message": "Endpoint tidak ditemukan",
		})
	})

	return r
}

func closeDB(db *gorm.DB) {
	if db == nil {
		return
	}
	if sqlDB, err := db.DB(); err == nil {
		if cerr := sqlDB.Close(); cerr != nil {
			log.Printf("Peringatan menutup koneksi database: %v", cerr)
		}
	}
}

func runBootstrapAdminCLI() error {
	if err := config.ValidateStartupConfig(); err != nil {
		return fmt.Errorf("konfigurasi aplikasi tidak valid: %w", err)
	}
	db, err := config.OpenDB()
	if err != nil {
		return err
	}
	defer closeDB(db)

	if err := migrations.RunSchemaMigrations(db); err != nil {
		return fmt.Errorf("gagal migrasi skema database: %w", err)
	}
	return migrations.BootstrapAdminFromEnv(db)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "bootstrap-admin" {
		if err := runBootstrapAdminCLI(); err != nil {
			log.Fatalf("Gagal bootstrap Admin: %v", err)
		}
		return
	}

	if err := config.ValidateStartupConfig(); err != nil {
		log.Fatalf("Konfigurasi aplikasi tidak valid: %v", err)
	}
	db := config.ConnectDB()
	migrations.RunMigrations(db)
	r := setupRouter(db)
	logReleaseMetadata()

	port := config.GetEnv("PORT", "8080")
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Println("Server Gin berjalan di http://localhost:" + port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Gagal menjalankan server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Menutup server secara graceful...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Gagal menutup server cleanly: %v", err)
	}
	log.Println("Server berhenti dengan aman.")
}
