package migrations

import (
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/lysonmnk/rest-api-gin/config"
	"github.com/lysonmnk/rest-api-gin/middleware"
	"github.com/lysonmnk/rest-api-gin/models"
	"gorm.io/gorm"
)

var (
	seedUsernamePattern  = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`)
	weakSeedPasswords    = map[string]bool{"admin": true, "admin123": true, "password": true, "password123": true, "12345678": true, "123456789012": true, "qwerty": true, "changeme": true}
)

// ErrUnsafeMigrationData menandakan data existing memiliki nilai NULL/invalid yang tidak aman diperbaiki otomatis.
var ErrUnsafeMigrationData = errors.New("migrasi dihentikan: ditemukan data NULL/invalid yang tidak aman diperbaiki otomatis")

func hashSeedPassword(password string) (string, error) {
	hashed, err := middleware.HashPassword(password)
	if err != nil {
		return "", fmt.Errorf("gagal melakukan hash password seed: %w", err)
	}
	return hashed, nil
}

func auditAndBackfillExistingData(db *gorm.DB) error {
	if db.Migrator().HasTable(&models.Book{}) &&
		db.Migrator().HasColumn(&models.Book{}, "title") &&
		db.Migrator().HasColumn(&models.Book{}, "author") {
		var badCount int64
		if err := db.Model(&models.Book{}).Where("title IS NULL OR author IS NULL").Count(&badCount).Error; err != nil {
			return fmt.Errorf("gagal mengaudit books NULL: %w", err)
		}
		if badCount > 0 {
			var sampleIDs []uint
			_ = db.Model(&models.Book{}).Where("title IS NULL OR author IS NULL").Order("id asc").Limit(20).Pluck("id", &sampleIDs)
			return fmt.Errorf("%w: %d record books memiliki title atau author NULL (sample id=%v)", ErrUnsafeMigrationData, badCount, sampleIDs)
		}
	}

	if db.Migrator().HasTable(&models.Loan{}) &&
		db.Migrator().HasColumn(&models.Loan{}, "status") &&
		db.Migrator().HasColumn(&models.Loan{}, "borrowed_at") &&
		db.Migrator().HasColumn(&models.Loan{}, "due_at") {
		cond := "status IS NULL OR borrowed_at IS NULL OR due_at IS NULL OR status NOT IN (?, ?)"
		var badCount int64
		if err := db.Model(&models.Loan{}).Where(cond, models.LoanStatusBorrowed, models.LoanStatusReturned).Count(&badCount).Error; err != nil {
			return fmt.Errorf("gagal mengaudit loans NULL/invalid: %w", err)
		}
		if badCount > 0 {
			var sampleIDs []uint
			_ = db.Model(&models.Loan{}).Where(cond, models.LoanStatusBorrowed, models.LoanStatusReturned).Order("id asc").Limit(20).Pluck("id", &sampleIDs)
			return fmt.Errorf("%w: %d record loans memiliki status/borrowed_at/due_at NULL atau status invalid (sample id=%v)", ErrUnsafeMigrationData, badCount, sampleIDs)
		}
	}

	if db.Migrator().HasTable(&models.User{}) {
		if db.Migrator().HasColumn(&models.User{}, "role") {
			res := db.Model(&models.User{}).Where("role IS NULL OR TRIM(role) = ''").Update("role", models.RoleUser)
			if res.Error != nil {
				return fmt.Errorf("gagal backfill role user: %w", res.Error)
			}
			if res.RowsAffected > 0 {
				log.Printf("Migrasi: %d akun pengguna dengan role NULL/kosong di-backfill ke role non-admin '%s'.", res.RowsAffected, models.RoleUser)
			}
		}
		if db.Migrator().HasColumn(&models.User{}, "token_version") {
			if err := db.Model(&models.User{}).Where("token_version = 0 OR token_version IS NULL").Update("token_version", 1).Error; err != nil {
				return fmt.Errorf("gagal backfill token_version user: %w", err)
			}
		}
	}

	return nil
}

func ensureColumnNotNull(db *gorm.DB, table, column string) error {
	var isNullable string
	err := db.Raw(
		`SELECT is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`,
		table, column,
	).Scan(&isNullable).Error
	if err != nil {
		return fmt.Errorf("gagal memeriksa nullability %s.%s: %w", table, column, err)
	}
	if isNullable == "YES" {
		sql := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL", table, column)
		if err := db.Exec(sql).Error; err != nil {
			return fmt.Errorf("gagal menerapkan NOT NULL pada %s.%s: %w", table, column, err)
		}
	}
	return nil
}

func ensureLoanStatusCheckConstraint(db *gorm.DB) error {
	var existingCount int64
	err := db.Raw(`
		SELECT COUNT(*) FROM pg_constraint
		WHERE conrelid = 'loans'::regclass
		  AND contype = 'c'
		  AND (conname = 'chk_loans_status' OR pg_get_constraintdef(oid) ILIKE '%status%')
	`).Scan(&existingCount).Error
	if err != nil {
		return fmt.Errorf("gagal memeriksa constraint chk_loans_status: %w", err)
	}
	if existingCount == 0 {
		if err := db.Exec(`ALTER TABLE loans ADD CONSTRAINT chk_loans_status CHECK (status IN ('borrowed', 'returned'))`).Error; err != nil {
			return fmt.Errorf("gagal menambahkan constraint chk_loans_status: %w", err)
		}
	}
	return nil
}

// RunSchemaMigrations menjalankan audit data, migrasi skema tabel, backfill aman, dan penegakan constraint tanpa user seeding.
func RunSchemaMigrations(db *gorm.DB) error {
	// 1. Audit record eksisting dan lakukan backfill aman (hanya kolom yang maknanya pasti, mis. role non-admin).
	if err := auditAndBackfillExistingData(db); err != nil {
		return err
	}

	// 2. Migrasi skema tabel Book, User, dan Loan (non-destruktif).
	if err := db.AutoMigrate(&models.Book{}, &models.User{}, &models.Loan{}); err != nil {
		return fmt.Errorf("gagal migrasi skema database: %w", err)
	}

	// 3. Backfill lanjutan untuk kolom yang mungkin baru ditambahkan pada tabel legacy.
	if err := db.Model(&models.User{}).Where("token_version = 0 OR token_version IS NULL").Update("token_version", 1).Error; err != nil {
		return fmt.Errorf("gagal backfill token_version: %w", err)
	}
	if err := db.Model(&models.User{}).Where("role IS NULL OR TRIM(role) = ''").Update("role", models.RoleUser).Error; err != nil {
		return fmt.Errorf("gagal backfill role user: %w", err)
	}

	// 4. Penegakan constraint khusus PostgreSQL secara idempoten (NOT NULL + CHECK + partial unique index).
	if db.Dialector.Name() == "postgres" {
		if err := auditAndBackfillExistingData(db); err != nil {
			return err
		}
		notNullTargets := [][2]string{
			{"books", "title"},
			{"books", "author"},
			{"loans", "status"},
			{"loans", "borrowed_at"},
			{"loans", "due_at"},
			{"users", "role"},
		}
		for _, target := range notNullTargets {
			if err := ensureColumnNotNull(db, target[0], target[1]); err != nil {
				return err
			}
		}
		if err := ensureLoanStatusCheckConstraint(db); err != nil {
			return err
		}
		if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_loans_active_user_book ON loans (user_id, book_id) WHERE status = 'borrowed'`).Error; err != nil {
			return fmt.Errorf("gagal membuat index pinjaman aktif: %w", err)
		}
	}
	return nil
}

func seedInitialData(db *gorm.DB) error {
	// Seeding akun awal: nonaktif otomatis di mode release kecuali SEED_ADMIN_* diberikan eksplisit.
	var userCount int64
	if err := db.Model(&models.User{}).Count(&userCount).Error; err != nil {
		return fmt.Errorf("gagal menghitung user saat seeding: %w", err)
	}
	if userCount == 0 {
		seedUser := strings.TrimSpace(os.Getenv("SEED_ADMIN_USERNAME"))
		seedPass := os.Getenv("SEED_ADMIN_PASSWORD")
		if (seedUser == "") != (seedPass == "") {
			return errors.New("SEED_ADMIN_USERNAME dan SEED_ADMIN_PASSWORD harus diset berpasangan")
		}
		if seedUser != "" && seedPass != "" {
			if err := BootstrapAdmin(db, seedUser, seedPass, "Administrator"); err != nil {
				return err
			}
		} else if config.IsReleaseMode() {
			log.Println("Migrasi release: default admin seed dinonaktifkan. Gunakan SEED_ADMIN_USERNAME/SEED_ADMIN_PASSWORD atau subcommand 'bootstrap-admin'.")
		} else {
			adminHash, err := hashSeedPassword("admin123")
			if err != nil {
				return err
			}
			lysonHash, err := hashSeedPassword("password123")
			if err != nil {
				return err
			}
			if err := db.Create(&models.User{
				Username:     "admin",
				Password:     adminHash,
				FullName:     "Administrator",
				Role:         models.RoleAdmin,
				TokenVersion: 1,
			}).Error; err != nil {
				return fmt.Errorf("gagal seeding user admin: %w", err)
			}
			if err := db.Create(&models.User{
				Username:     "lyson",
				Password:     lysonHash,
				FullName:     "Lyson Manik",
				Role:         models.RoleMember,
				TokenVersion: 1,
			}).Error; err != nil {
				return fmt.Errorf("gagal seeding user lyson: %w", err)
			}
			log.Println("Seeding (dev/test): Akun contoh admin dan lyson berhasil dibuat.")
		}
	}

	// Seeding data awal koleksi buku jika belum ada.
	var bookCount int64
	if err := db.Model(&models.Book{}).Count(&bookCount).Error; err != nil {
		return fmt.Errorf("gagal menghitung buku saat seeding: %w", err)
	}
	if bookCount == 0 {
		sampleBooks := []models.Book{
			{Title: "Belajar Go dari Nol", Author: "Ayu Lestari", Category: "Pemrograman", Description: "Panduan praktis memahami sintaks, konkurensi, dan idiomatic Go.", ISBN: "978-602-001-A", PublishYear: 2023, Stock: 15, IsBookmarked: true},
			{Title: "Web API Modern dengan Gin", Author: "Bima Pratama", Category: "Web & API", Description: "Membangun REST API cepat, middleware aman, dan routing terstruktur.", ISBN: "978-602-002-B", PublishYear: 2024, Stock: 12, IsBookmarked: false},
			{Title: "Pemrograman Berbasis Web (PABWE)", Author: "Lyson Manik", Category: "Web & API", Description: "Arsitektur full-stack modern dari backend API hingga antarmuka responsif.", ISBN: "978-623-001-L", PublishYear: 2025, Stock: 25, IsBookmarked: true},
			{Title: "Algoritma & Struktur Data", Author: "Lyson Manik", Category: "Algoritma", Description: "Analisis kompleksitas, graph traversal, dan struktur data inti.", ISBN: "978-623-002-M", PublishYear: 2024, Stock: 4, IsBookmarked: false},
			{Title: "Basis Data Relasional & PostgreSQL", Author: "Lyson Manik", Category: "Basis Data", Description: "Perancangan skema, indexing, dan optimasi query PostgreSQL.", ISBN: "978-623-003-P", PublishYear: 2025, Stock: 30, IsBookmarked: false},
		}
		for _, b := range sampleBooks {
			if err := db.Create(&b).Error; err != nil {
				return fmt.Errorf("gagal seeding buku %s: %w", b.Title, err)
			}
		}
		log.Println("Seeding: Data koleksi buku awal berhasil dimasukkan.")
	}
	return nil
}

// RunMigrationsWithError menjalankan migrasi skema beserta seeding awal sesuai kebijakan environment.
func RunMigrationsWithError(db *gorm.DB) error {
	if err := RunSchemaMigrations(db); err != nil {
		return err
	}
	return seedInitialData(db)
}

// BootstrapAdmin membuat akun Administrator secara eksplisit dengan validasi kekuatan password dan tanpa menimpa akun existing.
func BootstrapAdmin(db *gorm.DB, username, password, fullName string) error {
	uname := strings.TrimSpace(username)
	if !seedUsernamePattern.MatchString(uname) {
		return errors.New("username bootstrap admin harus 3-32 karakter alfanumerik/._-")
	}
	if strings.TrimSpace(password) == "" || utf8.RuneCountInString(password) < 12 || len(password) > 72 {
		return errors.New("password bootstrap admin minimal 12 karakter dan maksimal 72 byte")
	}
	lowerPwd := strings.ToLower(strings.TrimSpace(password))
	if weakSeedPasswords[lowerPwd] ||
		lowerPwd == strings.ToLower(uname) ||
		strings.HasPrefix(lowerPwd, "ganti-dengan-") ||
		strings.HasPrefix(lowerPwd, "change-me") ||
		strings.HasPrefix(lowerPwd, "dev-change-this") {
		return errors.New("password bootstrap admin terlalu lemah atau menggunakan nilai bawaan/placeholder")
	}

	var existing int64
	if err := db.Model(&models.User{}).Where("username = ?", uname).Count(&existing).Error; err != nil {
		return fmt.Errorf("gagal memeriksa akun existing: %w", err)
	}
	if existing > 0 {
		return fmt.Errorf("akun '%s' sudah terdaftar; tidak menimpa atau mengubah akun existing", uname)
	}

	name := strings.TrimSpace(fullName)
	if name == "" {
		name = "Administrator"
	}
	hashed, err := hashSeedPassword(password)
	if err != nil {
		return err
	}
	created := models.User{
		Username:     uname,
		Password:     hashed,
		FullName:     name,
		Role:         models.RoleAdmin,
		TokenVersion: 1,
	}
	if err := db.Create(&created).Error; err != nil {
		return fmt.Errorf("gagal membuat akun admin: %w", err)
	}
	var verified models.User
	if err := db.Select("id", "role").First(&verified, created.ID).Error; err != nil || verified.ID == 0 || verified.Role != models.RoleAdmin {
		return errors.New("verifikasi pembuatan akun admin gagal")
	}
	log.Printf("Bootstrap Admin: akun '%s' berhasil dibuat.", uname)
	return nil
}

// BootstrapAdminFromEnv membaca SEED_ADMIN_USERNAME dan SEED_ADMIN_PASSWORD dari env untuk membuat Admin awal.
func BootstrapAdminFromEnv(db *gorm.DB) error {
	uname := strings.TrimSpace(os.Getenv("SEED_ADMIN_USERNAME"))
	pwd := os.Getenv("SEED_ADMIN_PASSWORD")
	if uname == "" || pwd == "" {
		return errors.New("SEED_ADMIN_USERNAME dan SEED_ADMIN_PASSWORD wajib diset untuk bootstrap-admin")
	}
	return BootstrapAdmin(db, uname, pwd, os.Getenv("SEED_ADMIN_FULLNAME"))
}

// RunMigrations menjalankan migrasi skema tabel dan seeding data awal serta menghentikan aplikasi bila gagal.
func RunMigrations(db *gorm.DB) {
	if err := RunMigrationsWithError(db); err != nil {
		log.Fatalf("%v", err)
	}
}
